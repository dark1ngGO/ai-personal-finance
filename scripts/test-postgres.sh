#!/usr/bin/env bash
set -euo pipefail
umask 077

root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd -P)
tmp=$(cd -- "${TMPDIR:-/tmp}" && mktemp -d "$PWD/finance-postgres.XXXXXXXX")
compose_file="$root/backend/integration/postgres/compose.yaml"
image='postgres:17.12-alpine3.24@sha256:df4939fd88f9ee26401fafed5288c170bd5898da6bf640aa904192aed8f18c1c'
created=0
child=''
watchdog=''
starting=0
operation_count=0
cleaning=0
signal_status=0
signal_count=0
exec 3>&1 4>&2

# Every bounded command runs in a job-control group owned by this shell.
# Keep the supervisor in this shell even when a caller needs stdout.
set -m
bounded() {
    local seconds=$1 status=0 operation
    shift
    # EXIT cleanup can call bounded while an interrupted invocation still
    # owns its deadline marker. Give each invocation its own directory.
    operation_count=$((operation_count + 1))
    operation="$tmp/operation-$operation_count"
    mkdir "$operation" || return "$?"
    starting=1
    (set +m; "$@") &
    child=$!
    (
        set +m
        sleep "$seconds"
        group_running "$child" || exit 0
        # The parent claims the same directory on normal completion.
        mkdir "$operation/finished" 2>/dev/null || exit 0
        : > "$operation/deadline"
        printf 'PostgreSQL integration: deadline exceeded (%ss)\n' "$seconds" >&2
        terminate_group "$child"
    ) </dev/null >/dev/null &
    watchdog=$!
    starting=0
    if [[ $signal_status != 0 && $cleaning == 0 ]]; then
        interrupted
    fi

    wait_managed "$child" || status=$?
    # A successful leader can leave workers behind too. Wait for the
    # whole group to exit or for the deadline to be claimed.
    while [[ ! -d $operation/finished ]] && group_running "$child"; do
        sleep 0.02
    done
    if mkdir "$operation/finished" 2>/dev/null; then
        kill -TERM -- "-$watchdog" 2>/dev/null || true
    fi
    # If the watchdog won, join it even when the group leader exited on
    # TERM. Other members can still be alive until the grace period ends.
    wait_managed "$watchdog" 2>/dev/null || true
    child=''
    watchdog=''
    if [[ -f $operation/deadline ]]; then
        status=124
        rm -- "$operation/deadline" || return 124
    fi
    rmdir -- "$operation/finished" "$operation" || { if [[ $status == 0 ]]; then status=1; fi; }
    return "$status"
}

wait_managed() {
    local status seen_signal
    while :; do
        seen_signal=$signal_count
        status=0
        wait "$1" || status=$?
        if [[ $signal_count == "$seen_signal" ]]; then return "$status"; fi
    done
}

group_running() {
    local file stat state parent group rest
    kill -0 -- "-$1" 2>/dev/null || return 1
    [[ -r /proc/self/stat ]] || return 0

    # Linux can retain orphaned zombies when PID 1 does not reap them.
    # kill -0 sees these entries even though the command has finished.
    for file in /proc/[0-9]*/stat; do
        if IFS= read -r stat < "$file"; then
            read -r state parent group rest <<< "${stat##*) }"
            if [[ $group == "$1" && $state != Z && $state != X ]]; then return 0; fi
        fi
    done 2>/dev/null
    return 1
}

terminate_group() {
    if kill -TERM -- "-$1" 2>/dev/null; then
        sleep 2
        kill -KILL -- "-$1" 2>/dev/null || true
    fi
}

capture() {
    local destination=$1
    shift
    bounded "$@" > "$tmp/command.stdout" || return "$?"
    # Read a completed file. The active command never lives in a subshell
    # created for command substitution.
    printf -v "$destination" '%s' "$(< "$tmp/command.stdout")"
}

compose() {
    COMPOSE_DISABLE_ENV_FILE=1 docker compose --env-file "$tmp/compose.env" \
        --project-directory "$tmp" -f "$compose_file" -p "$project" "$@"
}

container_owned() {
    bounded 5 docker container inspect "$1" > "$tmp/ownership.json" || return "$?"
    jq -e --arg id "$1" --arg project "$project" --arg run "$run" '
        .[0] | .Id == $id
        and .Config.Labels["com.docker.compose.project"] == $project
        and .Config.Labels["com.docker.compose.service"] == "db"
        and .Config.Labels["finance.postgres-integration.run"] == $run' "$tmp/ownership.json" >/dev/null
}

network_owned() {
    bounded 5 docker network inspect "$1" > "$tmp/ownership.json" || return "$?"
    jq -e --arg id "$1" --arg project "$project" --arg run "$run" '
        .[0] | .Id == $id and .Name == ($project + "_integration")
        and .Labels["com.docker.compose.project"] == $project
        and .Labels["com.docker.compose.network"] == "integration"
        and .Labels["finance.postgres-integration.run"] == $run' "$tmp/ownership.json" >/dev/null
}

cleanup() {
    local status=$? failed=0 ids id
    trap - EXIT
    cleaning=1
    # EXIT may run under a bounded operation's temporary redirections.
    exec 2>&4
    if [[ $created == 1 ]]; then
        ids=''
        capture ids 5 docker ps -aq --no-trunc --filter "label=com.docker.compose.project=$project" || { printf 'Docker cleanup enumeration failed\n' >&2; failed=1; }
        for id in $ids; do
            if ! container_owned "$id" || ! bounded 10 docker rm -f "$id" >/dev/null; then
                printf 'Container cleanup refused or failed: %s\n' "$id" >&2
                failed=1
            fi
        done
        ids=''
        capture ids 5 docker network ls -q --no-trunc --filter "label=com.docker.compose.project=$project" || { printf 'Docker cleanup enumeration failed\n' >&2; failed=1; }
        for id in $ids; do
            if ! network_owned "$id" || ! bounded 10 docker network rm "$id" >/dev/null; then
                printf 'Network cleanup refused or failed: %s\n' "$id" >&2
                failed=1
            fi
        done
        if [[ $failed == 0 ]]; then
            printf 'Cleaned PostgreSQL integration project %s\n' "$project" >&3
        fi
    fi
    rm -rf -- "$tmp" || failed=1
    if [[ $status == 0 ]]; then status=$signal_status; fi
    if [[ $status == 0 ]]; then status=$failed; fi
    exit "$status"
}

interrupted() {
    cleaning=1
    if [[ -n $watchdog ]]; then
        kill -TERM -- "-$watchdog" 2>/dev/null || true
        wait_managed "$watchdog" 2>/dev/null || true
    fi
    if [[ -n $child ]]; then
        terminate_group "$child"
        wait_managed "$child" 2>/dev/null || true
    fi
    exit "$signal_status"
}

record_signal() {
    signal_count=$((signal_count + 1))
    if [[ $signal_status == 0 ]]; then signal_status=$1; fi
    # Finish registering the PIDs if a signal arrives during launch. During
    # cleanup, keep processing owned resources with their existing budgets.
    if [[ $starting == 0 && $cleaning == 0 ]]; then interrupted; fi
}

trap cleanup EXIT
trap 'record_signal 130' INT
trap 'record_signal 143' TERM
for tool in docker jq go od; do command -v "$tool" >/dev/null; done
# Compose settings may change project selection or orphan handling.
for key in $(compgen -e); do
    case "$key" in COMPOSE_*) unset "$key" ;; esac
done
random_hex() { od -An -N16 -tx1 /dev/urandom | tr -d ' \n'; }
run=$(random_hex)
password=$(random_hex)
[[ $run =~ ^[0-9a-f]{32}$ && $password =~ ^[0-9a-f]{32}$ ]]
project="finance-pg-$run"
user="suite_$run"
database="control_$run"
printf 'TEST_POSTGRES_RUN=%s\nTEST_POSTGRES_USER=%s\nTEST_POSTGRES_PASSWORD=%s\nTEST_POSTGRES_DB=%s\n' \
    "$run" "$user" "$password" "$database" > "$tmp/compose.env"
unset TEST_POSTGRES_RUN TEST_POSTGRES_USER TEST_POSTGRES_PASSWORD TEST_POSTGRES_DB

printf 'Preparing PostgreSQL integration project %s\n' "$project"
bounded 5 docker compose version
for resource in container network volume; do
    capture ids 5 docker "$resource" ls -q --filter "label=com.docker.compose.project=$project"
    [[ -z $ids ]] || { printf 'Docker project collision\n' >&2; exit 1; }
done
capture ids 5 docker network ls --format '{{.Name}}'
if grep -Fxq -- "${project}_integration" <<< "$ids"; then
    printf 'Docker network name collision\n' >&2
    exit 1
fi
capture ids 5 docker ps -a --format '{{.Names}}'
if grep -Fxq -- "${project}-db-1" <<< "$ids"; then
    printf 'Docker container name collision\n' >&2
    exit 1
fi

bounded 10 compose config --format json > "$tmp/compose.json"
jq -e --arg project "$project" --arg image "$image" --arg run "$run" '
    .name == $project and (.services | keys) == ["db"]
    and ((.volumes // {}) | length) == 0
    and (.networks | keys) == ["integration"]
    and .networks.integration.name == ($project + "_integration")
    and .networks.integration.labels["finance.postgres-integration.run"] == $run
    and (.services.db |
        .image == $image and .labels["finance.postgres-integration.run"] == $run
        and .environment.PGDATA == "/var/lib/postgresql/data"
        and .tmpfs == ["/var/lib/postgresql/data"]
        and ((.volumes // []) | length) == 0
        and ((.network_mode // "") == "")
        and (.networks | keys) == ["integration"]
        and (.ports | length) == 1
        and (.ports[0] | .host_ip == "127.0.0.1" and .target == 5432
            and ((.published // "0") | tostring) == "0"))' "$tmp/compose.json" >/dev/null
if ! bounded 5 docker image inspect "$image" >/dev/null 2>&1; then
    bounded 120 docker pull "$image"
fi
capture image_id 5 docker image inspect --format '{{.Id}}' "$image"

created=1
bounded 25 compose create --pull never
capture container 5 compose ps -a -q db
[[ $container =~ ^[0-9a-f]{64}$ ]]
container_owned "$container"
capture network 5 docker network inspect --format '{{.Id}}' "${project}_integration"
network_owned "$network"
bounded 15 docker start "$container" >/dev/null
bounded 5 docker container inspect "$container" > "$tmp/container.json"
if ! port=$(jq -er --arg image_id "$image_id" --arg image "$image" --arg network "$network" --arg name "${project}_integration" '
    .[0] | select(.Config.Image == $image
        and (.Image == $image_id or .ImageManifestDescriptor.digest == $image_id)
        and ((.Mounts // []) | all(.Type == "tmpfs" and .Destination == "/var/lib/postgresql/data"))
        and (.HostConfig.Tmpfs | keys) == ["/var/lib/postgresql/data"]
        and (.NetworkSettings.Networks | keys) == [$name]
        and .NetworkSettings.Networks[$name].NetworkID == $network
        and (.NetworkSettings.Ports["5432/tcp"] | length) == 1
        and .NetworkSettings.Ports["5432/tcp"][0].HostIp == "127.0.0.1")
    | .NetworkSettings.Ports["5432/tcp"][0].HostPort | select(test("^[0-9]{1,5}$"))' "$tmp/container.json"); then
    printf 'Unexpected PostgreSQL image ID, mount, network or published port\n' >&2
    exit 1
fi
bounded 5 docker exec "$container" sh -ec 'test "$(stat -f -c %T "$PGDATA")" = tmpfs'
printf 'Verified container %s, network %s, loopback port %s\n' "$container" "$network" "$port"

# Wait for the final TCP server, not the socket-only initialization server.
deadline=$((SECONDS + 40))
until bounded 4 docker exec "$container" pg_isready -q -h 127.0.0.1 -U "$user" -d "$database"; do
    if (( SECONDS >= deadline )); then printf 'PostgreSQL readiness timeout\n' >&2; exit 1; fi
    sleep 1
done
container_owned "$container"
bounded 8 docker exec "$container" psql -X -v ON_ERROR_STOP=1 -U "$user" -d "$database" \
    -c "COMMENT ON DATABASE \"$database\" IS '$run'" >/dev/null
printf '%s\n' "$port" "$user" "$password" "$database" "$run" > "$tmp/connect"

cd -- "$root/backend"
export FINANCE_POSTGRES_CONFIG="$tmp/connect" GOTOOLCHAIN=local GOPROXY=off GOENV=off GOWORK=off GOFLAGS=''
test_status=0
bounded 215 go test -mod=readonly -tags=postgres_integration -count=1 -timeout=3m -json ./integration/postgres \
    > "$tmp/go.json" || test_status=$?
json_status=0
jq -jr 'select(.Action == "output" or .Action == "build-output") | .Output' \
    "$tmp/go.json" 2>/dev/null || json_status=$?
if [[ $json_status != 0 ]]; then
    printf 'PostgreSQL test JSON processing failed (exit %s)\n' "$json_status" >&2
fi
if [[ $test_status != 0 ]]; then
    printf 'PostgreSQL test command failed (exit %s)\n' "$test_status" >&2
    exit "$test_status"
fi
if [[ $json_status != 0 ]]; then exit "$json_status"; fi
jq -es '
    [ .[] | select(.Action == "pass" and .Test != null) | .Test ] as $passed
    | ([.[] | select(.Action == "skip")] | length) == 0
      and any(.[]; .Action == "pass" and .Test == null)
      and (["TestPostgres", "TestPostgres/migrations", "TestPostgres/sql_invariants",
            "TestPostgres/bank_concurrency", "TestPostgres/goose_concurrency", "TestPostgres/cancel_ddl",
            "TestPostgres/auth_repository", "TestPostgres/auth_http",
            "TestPostgres/migrations/M01_clean_up", "TestPostgres/migrations/M02_repeat_up_preserves_rows_and_history",
            "TestPostgres/migrations/M03_transactional_rollback", "TestPostgres/migrations/M04_recovery",
            "TestPostgres/migrations/M05_down_then_up", "TestPostgres/bank_concurrency/commit_first",
            "TestPostgres/bank_concurrency/rollback_first", "TestPostgres/sql_invariants/approved_calendar_and_money/january_0001",
            "TestPostgres/sql_invariants/approved_calendar_and_money/december_9999"]
            - $passed | length) == 0' "$tmp/go.json" >/dev/null || {
    printf 'Missing required PostgreSQL test results or a test was skipped\n' >&2
    exit 1
}
printf 'Verified all mandatory PostgreSQL integration groups\n'
