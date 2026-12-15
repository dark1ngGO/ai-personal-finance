#!/usr/bin/env bash
set -euo pipefail
root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)
exec python3 -I - "$root" "${1:-backend}" "${2:-both}" <<'PY'
from contextlib import contextmanager
import json
import os
import pathlib
import secrets
import signal
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request

root = pathlib.Path(sys.argv[1])
first = sys.argv[2]
requested = sys.argv[3] if len(sys.argv) > 3 else "both"
if first not in {"backend", "frontend"} or requested not in {"both", "original", "scram"}:
    sys.exit("usage: test-transport.sh [backend|frontend] [both|original|scram]")
profile = "scram"
initdb_args = "--auth-host=scram-sha-256 --auth-local=trust"

project = "finance-transport-" + secrets.token_hex(8)
services = ("db-init", "backend", "frontend")
tags = {s: f"{project}-{s}:test" for s in services}
volumes = {"postgres-data": f"{project}-postgres", "proxy-socket": f"{project}-socket"}
docker = ["docker"]
armed = False


received_signal = None
maintenance_deadline = None
secondary = []
daemon_pending = False


class CommandFailure(RuntimeError):
    def __init__(self, message, status, *, stdout="", stderr="", sensitive_stdout=False):
        super().__init__(message)
        self.status = status
        self.stdout = stdout
        self.stderr = stderr
        self.sensitive_stdout = sensitive_stdout


def check_signal():
    if received_signal is not None and maintenance_deadline is None:
        raise CommandFailure(f"received signal {received_signal}", 128 + received_signal)


def signal_group(process, signum):
    try:
        os.killpg(process.pid, signum)
        return True
    except ProcessLookupError:
        return False
    except PermissionError as error:
        message = f"signal process group {process.pid}: {error}"
        if message not in secondary:
            secondary.append(message)
        if signum:
            try:
                process.send_signal(signum)
            except OSError as direct_error:
                secondary.append(f"signal process {process.pid}: {direct_error}")
        return process.poll() is None


def execute(op, args, timeout, env=None):
    global daemon_pending
    check_signal()
    expiry = time.monotonic() + timeout
    if maintenance_deadline is not None:
        expiry = min(expiry, maintenance_deadline - 3)
    if expiry <= time.monotonic():
        raise CommandFailure(f"{op}: maintenance deadline", 124)
    process = subprocess.Popen(args, text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                               start_new_session=True, env=env)
    try:
        while True:
            check_signal()
            remaining = expiry - time.monotonic()
            if remaining <= 0:
                raise CommandFailure(f"{op}: timeout ({timeout}s)", 124)
            try:
                out, err = process.communicate(timeout=min(remaining, 0.1))
                # The command is already reaped. Let the caller interpret its result.
                return process.returncode, out, err
            except subprocess.TimeoutExpired:
                continue
    except BaseException:
        daemon_pending |= args[0] == docker[0]
        signal_group(process, signal.SIGTERM)
        end = time.monotonic() + 1
        while time.monotonic() < end:
            process.poll()
            if not signal_group(process, 0):
                break
            time.sleep(0.05)
        if signal_group(process, 0):
            signal_group(process, signal.SIGKILL)
        try:
            process.communicate(timeout=2)
        except subprocess.TimeoutExpired:
            process.stdout.close()
            process.stderr.close()
            secondary.append(f"process group {process.pid} could not be fully reaped")
        raise


def run(op, *args, timeout=20, env=None, sensitive_stdout=False):
    status, out, err = execute(op, args, timeout, env)
    if status:
        # Expected failures are validated by their caller. A pending signal remains
        # latched and will stop the next main operation if the failure is handled.
        raise CommandFailure(f"{op}: exit {status}: {err.strip()}", status if status > 0 else 128 - status,
                             stdout=out, stderr=err, sensitive_stdout=sensitive_stdout)
    check_signal()
    return out.strip()


@contextmanager
def restoring(*operations):
    global maintenance_deadline
    primary = None
    try:
        yield
    except BaseException as error:
        primary = error
        raise
    finally:
        prior = maintenance_deadline
        maintenance_deadline = prior or (time.monotonic() + 20)
        failures = []
        try:
            for operation in operations:
                try:
                    operation()
                except Exception as error:
                    failures.append(f"restoration: {error}")
        finally:
            maintenance_deadline = prior
        secondary.extend(failures)
        if failures and primary is None:
            raise RuntimeError("temporary state restoration failed")


def inspect(kind, name):
    return json.loads(run(f"inspect {kind}", *docker, kind, "inspect", name, sensitive_stdout=True))[0]


def owned(obj, labels):
    return all((labels or {}).get(key) == value for key, value in obj.items())


def compose(op, *args, timeout=30):
    return run(op, *base, *args, timeout=timeout, sensitive_stdout=args[0] == "config")


def container(service):
    cid = compose("resolve service container", "ps", "-aq", service)
    data = inspect("container", cid)
    if not owned(
        {"com.docker.compose.project": project, "com.docker.compose.service": service},
        data["Config"]["Labels"],
    ):
        raise RuntimeError("foreign service container")
    return data


def http(base_url, path, method="GET"):
    try:
        response = urllib.request.urlopen(urllib.request.Request(base_url + path, method=method), timeout=3)
    except urllib.error.HTTPError as error:
        response = error
    with response:
        return response.status, response.read()


def assert_health(url):
    assert http(url, "/api/health") == (200, b'{"status":"ready","version":"v1"}\n')


def sql(statement):
    return compose("test database query", "exec", "-T", "db", "psql", "-XAt", "-v",
                   "ON_ERROR_STOP=1", "-U", "finance", "-d", "finance", "-c", statement)


def wait_ready(url):
    for _ in range(45):
        check_signal()
        try:
            assert_health(url)
            return
        except (OSError, AssertionError):
            time.sleep(1)
    raise RuntimeError("public readiness deadline")


def install_probe(*containers):
    source = pathlib.Path(tmp, "probe.go")
    source.write_text(r'''package main
import (
    "context"
    "errors"
    "encoding/json"
    "fmt"
    "io"
    "net"
    "net/http"
    "os"
    "syscall"
    "time"
)
func main() {
    const dir = "/run/finance-proxy/"
    const addr = dir+"backend.sock"
    var err error
    switch os.Args[1] {
    case "echo":
        listener, e := net.Listen("unix", dir+"echo.sock")
        if e != nil { panic(e) }
        if e := os.Chmod(dir+"echo.sock",0660); e != nil { panic(e) }
        server := &http.Server{Handler:http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
            fields := map[string][]string{"uri":{r.RequestURI}}
            for _, key := range []string{"X-Real-IP","X-Forwarded-For","Forwarded","X-Forwarded-Proto","X-Forwarded-Host"} {
                fields[key]=r.Header.Values(key)
            }
            _ = json.NewEncoder(w).Encode(fields)
        })}
        time.AfterFunc(30*time.Second,func(){ _ = server.Close() })
        e = server.Serve(listener)
        if e != http.ErrServerClosed { panic(e) }
    case "routes":
        for _, network := range []string{"tcp", "unix"} {
            target := "127.0.0.1:8080"
            if network == "unix" { target = addr }
            client := &http.Client{Timeout: 3*time.Second, Transport:&http.Transport{
                DialContext: func(ctx context.Context, _, _ string) (net.Conn,error) {
                    return (&net.Dialer{}).DialContext(ctx,network,target)
                },
            }}
            check := func(method,path string, want int, body string) {
                request, e := http.NewRequest(method,"http://backend"+path,nil)
                if e != nil { panic(e) }
                response,e := client.Do(request)
                if e != nil { panic(e) }
                got,e := io.ReadAll(response.Body)
                _ = response.Body.Close()
                if e != nil || response.StatusCode != want || string(got) != body {
                    panic(fmt.Sprintf("%s %s: %d %q %v",network,path,response.StatusCode,got,e))
                }
            }
            check("GET","/api/health",200,"{\"status\":\"ready\",\"version\":\"v1\"}\n")
            check("POST","/api/v1/auth/login",404,"404 page not found\n")
            check("GET","/api/v1/auth/session",404,"404 page not found\n")
            check("POST","/api/v1/auth/logout",404,"404 page not found\n")
            check("GET","/swagger/?transport=1",404,"404 page not found\n")
        }
    case "peer":
        control, e := net.DialTimeout("tcp","frontend:80",3*time.Second)
        if e != nil { panic(e) }
        _ = control.Close()
        if _, e := net.LookupHost("backend"); e != nil { panic(e) }
        conn,e := net.DialTimeout("tcp","backend:8080",3*time.Second)
        if conn != nil { _ = conn.Close() }
        if !errors.Is(e,syscall.ECONNREFUSED) { panic(fmt.Sprint("expected backend TCP refusal, got ",e)) }
    case "dac":
        var conn net.Conn
        conn,err = net.DialTimeout("unix",addr,time.Second)
        if conn != nil { _ = conn.Close() }
        if errors.Is(err,syscall.EACCES) { return }
        panic(fmt.Sprint("expected EACCES, got ",err))
    case "rw":
        err = os.WriteFile(dir+"write-control",nil,0600)
        if err == nil { err = os.Remove(dir+"write-control") }
    case "ro":
        err = os.WriteFile(dir+"write-control",nil,0600)
        if errors.Is(err,syscall.EROFS) { return }
        panic(fmt.Sprint("expected EROFS, got ",err))
    case "metadata":
        for _, name := range []string{"", "backend.sock", "backend.sock.lock"} {
            info,e := os.Stat(dir+name)
            if e != nil { panic(e) }
            stat := info.Sys().(*syscall.Stat_t)
            mode := info.Mode().Perm()
            if info.Mode()&os.ModeSetgid != 0 { mode |= 02000 }
            fmt.Printf("%d:%d:%o\n",stat.Uid,stat.Gid,mode)
        }
    case "bad-dir":
        err = os.Chmod(dir,0750)
    case "restore-dir":
        err = os.Chmod(dir,0750|os.ModeSetgid)
    case "rollback":
        if _, e := os.Lstat(dir+"rollback.sock"); !errors.Is(e,os.ErrNotExist) {
            panic(fmt.Sprint("rollback socket still exists: ", e))
        }
    }
    if err != nil { panic(err) }
}
''')
    arch = run("resolve Docker architecture", *docker, "version", "--format", "{{.Server.Arch}}")
    if arch not in {"amd64", "arm64"}:
        raise RuntimeError(f"unsupported probe architecture: {arch}")
    binary = pathlib.Path(tmp, "transport-probe")
    run("build transport probe", "go", "build", "-o", str(binary), str(source), timeout=120,
        env={**os.environ, "GOOS": "linux", "GOARCH": arch, "CGO_ENABLED": "0",
             "GOCACHE": os.environ.get("GOCACHE", str(pathlib.Path(tmp, "go-cache"))), "GOTOOLCHAIN": "local"})
    for obj in containers:
        run("install disposable transport probe", *docker, "cp", str(binary), f"{obj['Id']}:/transport-probe")


def check_public_smoke():
    published = compose("resolve smoke HTTP address", "port", "frontend", "80")
    assert published.startswith("127.0.0.1:")
    url = "http://" + published
    wait_ready(url)
    status, page = http(url, "/")
    assert status == 200 and b"<title>Personal Finance Manager</title>" in page


def check_postgres():
    shell = r'''query() {
    env -i PATH=/usr/local/bin:/usr/bin:/bin LC_ALL=C PGCONNECT_TIMEOUT=3 \
        PGPASSFILE=/dev/null PGSERVICEFILE=/dev/null "$@"
}
tcp() {
    query "$1" psql -w -XAt -v ON_ERROR_STOP=1 -h 127.0.0.1 -p 5432 \
        -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c 'SELECT 1'
}
local_sql() {
    query psql -w -XAt -v ON_ERROR_STOP=1 -h /run/postgresql -p 5432 \
        -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "$1"
}
if [ "$1" = original ]; then
    test "$(tcp "PGPASSWORD=$POSTGRES_PASSWORD")" = 1
    printf '%s\n' 'Original policy: TCP SELECT 1 = 1 (connectivity)'
    exit
fi
test "$(local_sql "SELECT count(*) FROM pg_hba_file_rules WHERE error IS NOT NULL")" = 0
local_sql "SELECT rule_number,type,database,user_name,address,netmask,auth_method FROM pg_hba_file_rules ORDER BY rule_number"
# The generated host rules use plain selectors, a bare host type and concrete addresses or all.
# Reject other selector forms before deciding which rule matches, rather than silently skipping one.
test "$(local_sql "SELECT count(*) FROM pg_hba_file_rules WHERE type <> 'local' AND
  (type <> 'host' OR database NOT IN (ARRAY['all'], ARRAY['replication']) OR user_name <> ARRAY['all']
   OR coalesce(address,'') NOT IN ('127.0.0.1','::1','all') OR
   (address = '127.0.0.1' AND netmask IS DISTINCT FROM '255.255.255.255'))")" = 0
rule=$(local_sql "SELECT rule_number || ':' || auth_method FROM pg_hba_file_rules
 WHERE type = 'host' AND database = ARRAY['all'] AND user_name = ARRAY['all']
   AND address IN ('127.0.0.1','all') ORDER BY rule_number LIMIT 1")
printf 'P02 PASS first rule for TCP 127.0.0.1, user=%s database=%s: %s\n' "$POSTGRES_USER" "$POSTGRES_DB" "$rule"
test "${rule#*:}" = scram-sha-256
printf '%s\n' 'P03 PASS first matching rule uses SCRAM'
test "$(tcp "PGPASSWORD=$POSTGRES_PASSWORD")" = 1
printf '%s\n' 'P04 PASS TCP SELECT 1 = 1'
if diagnostic=$(tcp "PGPASSWORD=invalid-$POSTGRES_PASSWORD" 2>&1); then exit 1; fi
printf '%s\n' "$diagnostic" | grep -q 'password authentication failed'
printf '%s\n' 'P05 PASS wrong password rejected by authentication'
if diagnostic=$(query psql -w -XAt -v ON_ERROR_STOP=1 -h 127.0.0.1 -p 5432 \
    -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c 'SELECT 1' 2>&1); then exit 1; fi
printf '%s\n' "$diagnostic" | grep -q 'fe_sendauth: no password supplied'
printf '%s\n' 'P06 PASS no password supplied, no alternate credentials or prompt'
test "$(local_sql 'SELECT 1')" = 1
printf '%s\n' 'P07 PASS local Unix socket SELECT 1 = 1 without password'
test "$(tcp "PGPASSWORD=$POSTGRES_PASSWORD")" = 1
printf '%s\n' 'P08 PASS repeat TCP SELECT 1 = 1'
'''
    print(compose("PostgreSQL regression controls", "exec", "-T", "db", "sh", "-ec",
                  shell, "postgres-smoke", profile), flush=True)


def exercise():
    global armed
    config = json.loads(compose("resolve isolated configuration", "config", "--format", "json"))
    assert config["name"] == project
    assert {k: v["name"] for k, v in config["volumes"].items()} == volumes
    assert config["networks"]["default"]["name"] == f"{project}_default"
    assert not any(v.get("external") or v.get("driver_opts") for v in config["volumes"].values())
    for service, tag in tags.items():
        assert config["services"][service]["image"] == tag
        assert config["services"][service]["pull_policy"] == "build"
    db = config["services"]["db"]
    assert [(m["source"], m["target"]) for m in db["volumes"]] == [
        ("postgres-data", "/var/lib/postgresql/data")
    ]
    db_env = db.get("environment", {})
    assert set(db_env).issubset({"POSTGRES_USER", "POSTGRES_DB", "POSTGRES_PASSWORD", "POSTGRES_INITDB_ARGS"})
    if profile == "scram":
        assert db_env.get("POSTGRES_INITDB_ARGS") == initdb_args
    else:
        assert "POSTGRES_INITDB_ARGS" not in db_env
    print(json.dumps({"project": project, "profile": profile, "db_image": db["image"],
                      "volumes": volumes, "network": config["networks"]["default"]["name"],
                      "db_mounts": db["volumes"], "db_environment_keys": sorted(db_env),
                      "initdb_args": db_env.get("POSTGRES_INITDB_ARGS")}, sort_keys=True), flush=True)
    backend = config["services"]["backend"]
    frontend = config["services"]["frontend"]
    assert not backend.get("ports") and not db.get("ports")
    assert len(frontend["ports"]) == 1 and frontend["ports"][0]["host_ip"] == "127.0.0.1"
    assert str(frontend["ports"][0].get("published", "0")) == "0"
    assert backend["volumes"][0]["source"] == frontend["volumes"][0]["source"] == "proxy-socket"
    assert backend["volumes"][0]["target"] == frontend["volumes"][0]["target"] == "/run"
    assert not backend["volumes"][0].get("read_only") and frontend["volumes"][0]["read_only"]
    collisions = inventory()
    if collisions:
        raise RuntimeError(f"pre-existing test resources or discovery error: {collisions}")

    armed = True
    compose("build isolated application images", "build", timeout=600)
    run("create new isolated PostgreSQL volume", *docker, "volume", "create",
        "--label", f"com.docker.compose.project={project}",
        "--label", "com.docker.compose.volume=postgres-data", volumes["postgres-data"])
    pg_volume = inspect("volume", volumes["postgres-data"])
    assert pg_volume["Name"] == volumes["postgres-data"] and pg_volume["Driver"] == "local"
    assert owned({"com.docker.compose.project": project, "com.docker.compose.volume": "postgres-data"},
                 pg_volume["Labels"])
    assert not compose("confirm no application containers yet", "ps", "-aq")
    run("observe empty PostgreSQL volume", *docker, "run", "--rm", "--network", "none",
        "--name", f"{project}-volume-check",
        "--label", f"com.docker.compose.project={project}",
        "--label", "finance.transport.role=volume-check",
        "--mount", f"type=volume,src={volumes['postgres-data']},dst=/check,readonly,volume-nocopy",
        "--entrypoint", "sh", db["image"], "-ec", 'test -z "$(ls -A /check)"')
    print(f"observed new empty PostgreSQL volume: {pg_volume['Name']} (read-only, no copy)", flush=True)
    if profile == "original":
        compose("ordinary isolated docker compose up", "up", "-d", "--wait", "--wait-timeout", "120",
                timeout=150)
        assert container("db-init")["State"]["ExitCode"] == 0
        assert container("db-init")["State"]["Status"] == "exited"
        assert container("db")["State"]["Health"]["Status"] == "healthy"
        assert container("backend")["State"]["Health"]["Status"] == "healthy"
        mount = next(m for m in container("db")["Mounts"] if m["Destination"] == "/var/lib/postgresql/data")
        assert mount["Name"] == volumes["postgres-data"]
        check_public_smoke()
        check_postgres()
        print("PASS original deployment: ordinary compose up, db-init exited/0, readiness, HTML, exact health JSON and TCP connectivity", flush=True)
        return
    compose("prepare database and migrations", "up", "-d", "--no-build", "db-init", timeout=120)
    compose("wait for db-init", "wait", "db-init", timeout=90)
    run("create empty socket volume", *docker, "volume", "create",
        "--label", f"com.docker.compose.project={project}",
        "--label", "com.docker.compose.volume=proxy-socket", volumes["proxy-socket"])
    other = "frontend" if first == "backend" else "backend"
    compose("start first socket consumer", "up", "-d", "--no-build", "--no-deps", first, timeout=90)
    assert not compose("verify second consumer absent", "ps", "-aq", other)
    obj = container(first)
    mounts = [m for m in obj["Mounts"] if m["Destination"] == "/run"]
    assert len(mounts) == 1 and mounts[0]["Name"] == volumes["proxy-socket"]
    assert mounts[0]["RW"] is (first == "backend")
    print(f"first-mount {first} container={obj['Id']} image={obj['Image']} volume={mounts[0]['Name']} rw={mounts[0]['RW']}", flush=True)
    if first == "backend":
        install_probe(obj)
        compose("wait for first backend", "exec", "-T", "backend", "/app/server", "healthcheck")
        metadata = compose("first backend metadata", "exec", "-T", "backend", "/transport-probe", "metadata")
        assert metadata.splitlines() == expected_modes
    else:
        metadata = compose("first frontend metadata", "exec", "-T", "frontend", "stat", "-c",
                           "%u:%g:%a", "/run/finance-proxy")
        assert metadata == expected_modes[0]
    print(f"first-mount metadata: {metadata}", flush=True)
    compose("start isolated stack", "up", "-d", "--no-build", "--wait", "--wait-timeout", "120", timeout=150)
    assert container("db-init")["State"]["Status"] == "exited"
    assert container("db-init")["State"]["ExitCode"] == 0
    for service in ("db", "backend", "frontend"):
        state = container(service)["State"]
        assert state["Running"]
        if service != "frontend":
            assert state["Health"]["Status"] == "healthy"
    for key, name in volumes.items():
        assert owned({"com.docker.compose.project": project, "com.docker.compose.volume": key},
                     inspect("volume", name)["Labels"])
    front = container("frontend")
    back = container("backend")
    database = container("db")
    network = inspect("network", f"{project}_default")
    assert owned({"com.docker.compose.project": project, "com.docker.compose.network": "default"}, network["Labels"])
    for obj in (front, back, database):
        assert obj["NetworkSettings"]["Networks"][f"{project}_default"]["NetworkID"] == network["Id"]
    assert [(m["Name"], m["RW"]) for m in database["Mounts"]
            if m["Destination"] == "/var/lib/postgresql/data"] == [(volumes["postgres-data"], True)]

    for data, rw in ((front, False), (back, True)):
        mounts = [m for m in data["Mounts"] if m["Destination"] == "/run"]
        assert len(mounts) == 1 and mounts[0]["Name"] == volumes["proxy-socket"] and mounts[0]["RW"] is rw
    published = compose("resolve private HTTP address", "port", "frontend", "80")
    assert published.startswith("127.0.0.1:")
    url = "http://" + published
    wait_ready(url)
    print("P01 PASS PostgreSQL initialized and healthy", flush=True)
    print("P09 PASS db-init exited/0 and backend healthy under SCRAM", flush=True)
    check_postgres()
    check_public_smoke()
    assert http(url, "/swagger/?transport=1") == (404, b"404 page not found\n")
    for method, route in (("POST", "login"), ("GET", "session"), ("POST", "logout")):
        assert http(url, "/api/v1/auth/" + route, method) == (404, b"404 page not found\n")
    compose("backend loopback self-healthcheck", "exec", "-T", "backend", "/app/server", "healthcheck")
    install_probe(back, front, database)
    compose("check the two backend routers directly", "exec", "-T", "backend", "/transport-probe", "routes")
    compose("check Unix socket DAC", "exec", "-T", "-u", "65530:65530", "frontend", "/transport-probe", "dac")
    compose("check positive write control", "exec", "-T", "backend", "/transport-probe", "rw")
    compose("check read-only mount as the directory owner", "exec", "-T", "-u", "65532:65532",
            "frontend", "/transport-probe", "ro")
    try:
        compose("force second listener bind failure", "exec", "-T", "-e",
                "AUTH_PROXY_SOCKET=/run/finance-proxy/rollback.sock", "backend", "/app/server", timeout=5)
    except RuntimeError as error:
        if "could not bind TCP health listener" not in str(error):
            raise
    else:
        raise RuntimeError("second backend unexpectedly started")
    compose("confirm failed startup cleared its Unix socket", "exec", "-T", "backend", "/transport-probe", "rollback")
    compose("prepare invalid nonempty socket directory", "exec", "-T", "backend", "/transport-probe", "bad-dir")
    with restoring(lambda: compose("restore test directory mode", "exec", "-T", "backend", "/transport-probe", "restore-dir")):
        try:
            compose("reject invalid socket directory", "exec", "-T", "-e",
                    "AUTH_PROXY_SOCKET=/run/finance-proxy/rollback.sock", "backend", "/app/server", timeout=5)
        except RuntimeError as error:
            if "invalid socket volume permissions" not in str(error):
                raise
        else:
            raise RuntimeError("invalid socket volume was accepted")
        assert compose("confirm invalid mode was preserved", "exec", "-T", "frontend", "stat", "-c",
                       "%u:%g:%a", "/run/finance-proxy") == "65532:65531:750"

    echo_config = pathlib.Path(tmp, "echo.conf")
    config_path = root / "frontend" / "nginx.conf"
    echo_config.write_text(config_path.read_text().replace("/backend.sock", "/echo.sock"))
    compose("start isolated Unix echo handler", "exec", "-d", "-T", "backend", "/transport-probe", "echo")
    destination = f"{front['Id']}:/etc/nginx/conf.d/default.conf"
    with restoring(
        lambda: run("restore application proxy config", *docker, "cp", str(config_path), destination),
        lambda: compose("reload application proxy config", "exec", "-T", "frontend", "nginx", "-s", "reload"),
    ):
        run("install echo proxy config", *docker, "cp", str(echo_config), destination)
        compose("reload echo proxy config", "exec", "-T", "frontend", "nginx", "-s", "reload")
        for path in ("/api/probe?encoded=%2F&second=2", "/swagger/probe?encoded=%2F&second=2"):
            headers = {"X-Real-IP": "192.0.2.1", "X-Forwarded-For": "192.0.2.2",
                       "Forwarded": "for=192.0.2.3", "X-Forwarded-Proto": "https", "X-Forwarded-Host": "invalid.test"}
            for _ in range(25):
                check_signal()
                try:
                    with urllib.request.urlopen(urllib.request.Request(url + path, headers=headers), timeout=3) as response:
                        echoed = json.load(response)
                    break
                except urllib.error.HTTPError:
                    time.sleep(0.2)
            else:
                raise RuntimeError("echo HTTP response missing")
            assert echoed["uri"] == [path]
            assert len(echoed["X-Real-IP"]) == 1 and echoed["X-Real-IP"] != [headers["X-Real-IP"]]
            assert all(echoed[key] is None for key in headers if key != "X-Real-IP")
    wait_ready(url)


    check_permissions("startup")
    assert not any(m["Name"] == volumes["proxy-socket"] for m in container("db")["Mounts"])
    compose("peer TCP isolation and positive network control", "exec", "-T", "db",
            "/transport-probe", "peer")
    sql("CREATE TABLE transport_probe (id integer PRIMARY KEY, value text NOT NULL); "
        "INSERT INTO transport_probe VALUES (7, 'transport-sentinel')")
    schema_query = "SELECT version_id, is_applied FROM goose_db_version ORDER BY id"
    schema = sql(schema_query)
    assert schema.splitlines()[-1] == "1|t"
    expected = "7|transport-sentinel"
    assert sql("SELECT * FROM transport_probe ORDER BY id") == expected
    compose("restart backend", "restart", "backend", timeout=45)
    wait_ready(url)
    check_permissions("restart")
    assert sql("SELECT * FROM transport_probe ORDER BY id") == expected
    compose("abrupt backend stop", "kill", "-s", "SIGKILL", "backend")
    compose("recover backend from stale socket", "start", "backend")
    wait_ready(url)
    compose("recreate application containers", "up", "-d", "--no-build", "--force-recreate",
            "--no-deps", "backend", "frontend", timeout=90)
    new_url = "http://" + compose("resolve recreated HTTP address", "port", "frontend", "80")
    wait_ready(new_url)
    assert sql(schema_query) == schema
    install_probe(container("frontend"), container("backend"))
    check_permissions("recreate")
    assert sql("SELECT * FROM transport_probe ORDER BY id") == expected
    print("PASS: isolated startup, readiness, socket routing, peer isolation, restart, recovery and row preservation")


expected_modes = ["65532:65531:2750", "65532:65531:660", "65532:65531:600"]


def check_permissions(phase):
    modes = compose("socket metadata", "exec", "-T", "frontend", "stat", "-c", "%u:%g:%a",
                    "/run/finance-proxy", "/run/finance-proxy/backend.sock",
                    "/run/finance-proxy/backend.sock.lock").splitlines()
    assert modes == expected_modes
    workers = compose("worker groups", "exec", "-T", "frontend", "sh", "-ec",
                      'p=$(cat /tmp/nginx.pid); for w in $(cat /proc/$p/task/$p/children); '
                      'do grep "^Groups:.*[[:space:]]65531[[:space:]]" /proc/$w/status || exit 1; done')
    assert workers
    compose("check DAC", "exec", "-T", "-u", "65530:65530", "frontend", "/transport-probe", "dac")
    compose("check EROFS", "exec", "-T", "-u", "65532:65532", "frontend", "/transport-probe", "ro")
    compose("check RW control", "exec", "-T", "backend", "/transport-probe", "rw")
    print(f"{phase}: modes={modes}; DAC/RO/RW passed; worker groups:\n{workers}", flush=True)


def inventory():
    found = set()
    for kind, args, names in (
        ("container", ("ps", "-a", "--format", "{{.ID}} {{.Names}}", "--no-trunc"),
         {f"{project}-{s}-1" for s in (*services, "db")} | {f"{project}-volume-check"}),
        ("network", ("network", "ls", "--format", "{{.ID}} {{.Name}}", "--no-trunc"), {f"{project}_default"}),
        ("volume", ("volume", "ls", "--format", "{{.Name}} {{.Name}}"), set(volumes.values())),
        ("image", ("image", "ls", "--format", "{{.Repository}}:{{.Tag}} {{.Repository}}:{{.Tag}}"),
         set(tags.values())),
    ):
        key = "finance.transport.project" if kind == "image" else "com.docker.compose.project"
        for filtered in (False, True):
            try:
                rows = run(f"discover {kind}", *docker, *args,
                           *(("--filter", f"label={key}={project}") if filtered else ()), timeout=5).splitlines()
                for row in rows:
                    identifier, name = row.split()
                    if filtered or name in names:
                        found.add((kind, identifier))
            except Exception as error:
                secondary.append(f"inventory: {error}")
                found.add(("unknown", kind))
    return sorted(found)


def remove_owned(kind, identifier):
    obj = inspect(kind, identifier)
    if kind == "container":
        labels = obj["Config"]["Labels"] or {}
        service = labels.get("com.docker.compose.service")
        valid = service in (*services, "db") and obj["Name"] == f"/{project}-{service}-1" and owned(
            {"com.docker.compose.project": project, "com.docker.compose.oneoff": "False"}, labels)
        if obj["Name"] == f"/{project}-volume-check":
            valid = owned({"com.docker.compose.project": project, "finance.transport.role": "volume-check"},
                          labels)
        command = ("rm", "-f", obj["Id"])
    elif kind == "network":
        valid = obj["Name"] == f"{project}_default" and owned(
            {"com.docker.compose.project": project, "com.docker.compose.network": "default"}, obj["Labels"])
        command = ("network", "rm", obj["Id"])
    elif kind == "volume":
        valid = any(obj["Name"] == name and owned(
            {"com.docker.compose.project": project, "com.docker.compose.volume": key}, obj["Labels"])
                    for key, name in volumes.items())
        command = ("volume", "rm", obj["Name"])
    else:
        valid = identifier in tags.values() and identifier in (obj["RepoTags"] or []) and owned(
            {"finance.transport.project": project}, obj["Config"]["Labels"])
        command = ("image", "rm", identifier)
    if not valid:
        raise RuntimeError("ownership not confirmed")
    run(f"remove owned {kind}", *docker, *command, timeout=6)
    print(f"removed {kind} {identifier}", flush=True)


def cleanup():
    observed_empty = 0
    candidates = inventory()
    print(f"cleanup initial inventory: {candidates}", flush=True)
    while time.monotonic() < maintenance_deadline - 5:
        for kind, identifier in candidates:
            if kind == "unknown":
                continue
            try:
                remove_owned(kind, identifier)
            except Exception as error:
                message = f"cleanup {kind} {identifier}: {error}"
                if message not in secondary:
                    secondary.append(message)
        candidates = inventory()
        if not daemon_pending:
            break
        observed_empty = observed_empty + 1 if not candidates else 0
        if observed_empty == 3:
            break
        time.sleep(1)
    print(f"cleanup remaining inventory: {candidates}", flush=True)
    if daemon_pending:
        print("Docker daemon completion cannot be inferred from CLI termination; inventory is time-bounded.",
              file=sys.stderr)
    if candidates:
        secondary.append(f"remaining or unconfirmed resources: {candidates}")


def diagnose():
    for name, args in (("state", ("ps", "-a")), ("logs", ("logs", "--no-color", "--tail=30"))):
        try:
            print(compose(f"capture failure {name}", *args, timeout=5), flush=True)
        except Exception as error:
            secondary.append(f"diagnostic: {error}")


def interrupt(signum, _frame):
    global received_signal
    if received_signal is None:
        received_signal = signum


signal.signal(signal.SIGTERM, interrupt)
signal.signal(signal.SIGINT, interrupt)
def run_profile(selected):
    global profile, project, tags, volumes, armed, daemon_pending, maintenance_deadline, tmp, base
    profile = selected
    project = "finance-transport-" + secrets.token_hex(8)
    tags = {s: f"{project}-{s}:test" for s in services}
    volumes = {"postgres-data": f"{project}-postgres", "proxy-socket": f"{project}-socket"}
    armed = daemon_pending = False
    maintenance_deadline = None
    secondary.clear()
    with tempfile.TemporaryDirectory(prefix=project + "-") as tmp:
        override = pathlib.Path(tmp, "compose.yaml")
        override.write_text(
            "volumes:\n"
            + "".join(f"  {k}:\n    name: {v}\n" for k, v in volumes.items())
            + "services:\n"
            + (f'  db:\n    environment:\n      POSTGRES_INITDB_ARGS: "{initdb_args}"\n' if profile == "scram" else "")
            + "".join(f"  {s}:\n    image: {tag}\n    build:\n      labels:\n        finance.transport.project: {project}\n"
                      + ('    ports: !override ["127.0.0.1::80"]\n' if s == "frontend" else "")
                      for s, tag in tags.items())
        )
        pathlib.Path(tmp, "empty.env").touch()
        base = docker + ["compose", "--env-file", str(pathlib.Path(tmp, "empty.env")),
                         "--project-directory", str(root), "-p", project,
                         "-f", str(root / "compose.yaml"), "-f", str(override)]
        status = 0
        try:
            exercise()
            check_signal()
        except Exception as error:
            if isinstance(error, CommandFailure) and error.stdout and not error.sensitive_stdout:
                print(error.stdout, end="" if error.stdout.endswith("\n") else "\n", flush=True)
            print(f"{project}: {type(error).__name__}: {error}", file=sys.stderr, flush=True)
            status = getattr(error, "status", 1)
            if armed:
                maintenance_deadline = time.monotonic() + 15
                diagnose()
        finally:
            if armed:
                maintenance_deadline = time.monotonic() + 45
                try:
                    cleanup()
                except Exception as error:
                    secondary.append(f"cleanup: {error}")
        for error in secondary:
            print(error, file=sys.stderr)
        if status == 0 and received_signal is not None:
            status = 128 + received_signal
        return status or (2 if secondary else 0)

for selected in (("original", "scram") if requested == "both" else (requested,)):
    status = run_profile(selected)
    if status:
        sys.exit(status)
PY
