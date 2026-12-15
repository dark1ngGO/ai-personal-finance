# TASK-009.2.1 — Unix transport и Auth middleware

*Материал подготовлен AI.*

15 декабря 2026 г., Europe/Moscow. Инструмент — Codex на базе GPT-6. Точный вариант модели, фактическая длительность и стоимость неизвестны. Оригиналы PROMPT-084 и PROMPT-085 предоставлены во вложениях. PROMPT-084 подготовил план. PROMPT-085 разрешил реализацию в 22 файлах, изолированные локальные опыты и проверки. SHA этой задачи ожидает отдельного разрешения на коммит.

## База и публикация предыдущей задачи

Ветка `main`, HEAD и локальный `origin/main` — `d056e3de98249646ca26e330a0837503e1f935cd`. Единственная исходная правка — пользовательский unstaged `REPORT.md`. Staged diff пуст.

По сведениям руководителя TASK-009.2.H1 опубликована этим коммитом, 2 файла, 202 добавленные строки, push успешен. CI run [49361014621](https://github.com/dark1ngGO/ai-personal-finance/actions/runs/49361014621) — SUCCESS. postgres-integration — 37 с, job 151907807894. compose-smoke — 63 с, job 151907808192. verify — 50 с, job 151907808370. H01–H15 и EXP-074–077 — PASS, ERR-035 — CLOSED. В H14 руководитель принял успешный коммит и предоставленный конец вывода hook. Полный вывод pre-commit отсутствует. Предупреждение Redocly о localhost известно. OBS-088 — MONITORING, пятисекундный timeout в указанном CI не повторился. Первопричина предыдущего сбоя не подтверждена.

## Решения руководителя и фактический scope

Руководитель утвердил DEC-049–056 в PROMPT-085. DEC-039/040/046–048, FR-AUTH-001–003, NFR-API-001, NFR-DEPLOY-001/002 и соответствующие AC применены в границах TASK-009.2.1. DEC-033–038 сохранены. DEC-041–045 и итоговый login pipeline остаются этапами TASK-009.2.2/009.2.3.

| Решение | Изменение и файлы |
|---|---|
| DEC-049/050 | `backend/Dockerfile`, `frontend/Dockerfile`, `compose.yaml`. Project-scoped том в `/run`, одинаковый каталог `65532:65531` с mode `2750`, backend RW, frontend RO, дополнительная группа backend и членство пользователя worker в образе. PID Nginx перенесён в `/tmp`. |
| DEC-051/052 | `backend/cmd/server/main.go`, `backend/cmd/server/main_test.go`, `backend/internal/transport/unix.go`, `backend/internal/transport/unix_test.go`, `backend/internal/handler/health.go`, `backend/internal/handler/health_test.go`. Два listener и две регистрации, lifetime flock, проверка типов, UID и stale socket, rollback, общая остановка 10 с при бюджете Compose 15 с. |
| DEC-053/054 | `backend/internal/config/config.go`, `backend/internal/config/config_test.go`, `backend/internal/middleware/transport.go`, `frontend/nginx.conf`. Отдельная конфигурация backend, закрытая метка Unix ConnContext, проверка IP, точный Origin и доверенная схема для Secure. Один Unix upstream для двух location. |
| DEC-055 | `backend/internal/middleware/auth.go`, `backend/internal/middleware/auth_test.go`, `backend/internal/httpresponse/auth.go`, `backend/internal/handler/auth.go`, `backend/internal/handler/auth_test.go`, `backend/integration/postgres/auth_http_test.go`. Закрытый session context, accessors по значению, настоящий lookup в тестах и CSRF из существующей модели, контрактные ошибки и no-store. |
| DEC-056 / F1 | `scripts/test-transport.sh`. Прямой запрос к Unix, сравнение backend 404, echo через текущие proxy directives для URI, query и заголовков. Живой Swagger и полный AC-API-001 остаются NOT VERIFIED. |
| DEC-056 / F2 | `.github/workflows/ci.yml`. Только compose-smoke вызывает общий runner. Сохранены isolated PostgreSQL, db-init exited/0, readiness, SQL SELECT 1, HTML и health JSON. Добавлены проверки тома, транспорта и очистка по меткам. |
| DEC-005 | Этот журнал. Самопроверка разработчика, ограничение независимых доказательств, текущие результаты и ошибки. |

Production Auth маршруты отсутствуют на обоих listener. Доказательства middleware получены на тестовых handlers. Действия со спецификацией, SQL, service, repository, db-init и защищёнными процедурами находятся вне фактического diff.

## OBS-083 и OBS-084

Пробный `experiment.sh` работал в отдельном временном каталоге, с отдельными именами и метками Docker, без публикации порта и без PostgreSQL. Использован закреплённый базовый образ Nginx и scratch-образ с минимальным ARM64 probe. Docker Engine 29.9.3 linux/arm64, Compose 5.7.1, хост Darwin arm64. В каждом из двух порядков предварительно создавался пустой именованный том, затем отдельно создавался и стартовал первый контейнер. После старта обоих найден каталог `65532:65531 2750` и сокет `65532:65531 660`. Коллизия GID 65531 в образе отсутствовала. Master работал как UID/GID 0, workers — UID/GID 101 с дополнительным GID 65531. Через worker получен точный ответ echo `/swagger/?a=1`. Посторонний UID получил EACCES, RW positive control записал и удалил тестовый файл, тот же UID владельца каталога на RO mount получил EROFS. Restart frontend на непустом томе сохранил доступ. Финальный эксперимент завершился с кодом 0. Закрытие OBS определяет руководитель.

### Первичные отказы и исправления

| Наблюдение | Исправление и повтор |
|---|---|
| Docker API из обычной песочницы вернул permission denied. | Read-only Docker preflight и изолированные проверки выполнены через разрешённый режим. |
| Первый probe завершился кодом 128 при exec в остановленном Nginx. Диагностический повтор код 127 показал `open() "/run/nginx.pid" failed (30: Read-only file system)`. | Подтверждён фактический путь PID закреплённого образа. Поменян на `/tmp/nginx.pid` в пробном и рабочем образах. |
| После этого probe получил ожидаемый permission denied, но сам завершился с кодом 2, поскольку `os.IsPermission` не распознал обёрнутый net error. | Сменили проверку пробника на `errors.Is(err, syscall.EACCES)`. Оба порядка завершились с кодом 0. |
| Первый Go прогон код 1 из-за недоступного для записи кэша. Следующий показал запрет локального TCP bind в sandbox и слишком длинный путь test socket на Darwin. | Временный GOCACHE, разрешённый локальный loopback и короткий физический путь для Unix socket tests. |
| Первый `make verify` после запуска инструментов показал 2 errcheck и 2 staticcheck, код make 2. | Ошибки завершения закрыты в тестах, выражения упрощены. Повторный verify — код 0. |
| Compose сначала отверг ошибочно вставленный YAML, код 1. После исправления сборка выявила ошибочное место RUN в scratch-stage db-init, код 1. | Исправлена вложенность frontend dependency, подготовка каталога перенесена в build stage. Повторный Compose — код 0. |

## Доказательства и приёмка

| Проверка | Предусловие, команда, ожидаемое наблюдение и результат |
|---|---|
| Go, race и Darwin transport | `GOCACHE=/tmp/finance-00921-race GOTOOLCHAIN=local go test -race -mod=readonly ./...` из backend. Ожидались проход всех пакетов и отсутствие гонок. Код 0. Проверены независимые HTTP servers, graceful и forced shutdown, owner lock, stale, symlink, права и различные ошибки middleware. |
| Verify | `GOCACHE=/tmp/finance-00921-gocache GOTOOLCHAIN=local make verify`. Ожидались форматирование, vet, lint, Go/TS проверки, Vitest и frontend build. Код 0. Линтер Go — 0 issues, Vitest — 4 теста. Vite сообщил предупреждения MUI и временного outDir, сборка завершилась. |
| PostgreSQL integration | `make test-postgres` с временным GOCACHE. Изолированный PostgreSQL 17.12. Ожидались все обязательные группы, включая изменения HTTP-фикстур. Код 0, runner подтвердил обязательные группы и cleanup. Отказ по CSRF оставил исходную сессию, lookup подтверждает тот же снимок, успешный logout удаляет текущую строку. Истечение, отзыв и Unicode password прошли. |
| Compose | `./scripts/test-transport.sh`, локальный Docker Linux ARM64. Выделенный project, отдельные тома, сеть, теги и динамический loopback. Успешные прогоны подтверждают старт, точный health JSON из Nginx и loopback, точные 404 маршрутов, Unix echo, DAC и RO, restart, SIGKILL/recovery, recreate. После перезапуска сохранилась строка `7\|transport-sentinel`, после recreate сохранены история Goose и mode/владелец сокета. |
| Linux AMD64 | `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -mod=readonly ./cmd/server ./cmd/db-init`, код 0. Нативный runtime AMD64 — NOT VERIFIED до CI. |
| Git, scope и verify-task | Проверены ветка, оба SHA, staged diff, unstaged diff, новые файлы, пробельные ошибки, границы workflow, защищённые файлы и отсутствие временных артефактов в рабочем дереве. Результат независимого ревью отсутствует. |

| ID | Статус и граница |
|---|---|
| T01 | Локальный транспорт: PASS. Полный AC-API-001: NOT VERIFIED. |
| T02 | Локальные тесты и Compose rollback: PASS. |
| T03 | Lifetime lock, отсутствие удаления активного сокета, stale и SIGKILL recovery: PASS. |
| T04 | Graceful/forced shutdown, restart и recreate: PASS. |
| T05 | Пробный Docker copy-up в обоих порядках, DAC/RO, worker GID и recreate: PASS. OBS остаются OPEN до решения руководителя. |
| T06 | IP unit и Nginx echo с подменёнными headers: PASS. |
| T07 | Origin config/middleware и cookie: PASS в рамках тестовых handlers и конфигурации. |
| T08 | Session middleware с реальным lookup, expiry, revoke и сохранностью снимка: PASS. |
| T09 | CSRF и порядок проверок с наблюдением границ цепочки: PASS. |
| T10 | Точные 404 обоих listener и изоляция от peer: PASS. |
| T11 | Сохранность тестовых строк и истории схемы: PASS. Релизный сценарий v1 → v2: NOT VERIFIED. |
| T12 | Точный scope, документальная сверка и журнал: PASS. |
| T13 | PENDING. Независимое read-only ревью в чистой сессии. |
| T14 | PENDING. Автоматический pre-commit после разрешения коммита. |
| T15 | PENDING. Удалённый CI на опубликованном SHA. |

Итог verify-task — NOT VERIFIED до независимых проверок и разрешённой публикации. Реализация передана на независимое ревью. Изменений AI-обвязки нет. Новые глобальные идентификаторы ERR, OBS, EXP и DEC агентом не назначались.

## Итоговая сверка

13 изменённых и 9 новых файлов совпали со списком PROMPT-085. SHA-256 исходных 91 отслеживаемого файла — `89e4169fd6a6cb940ceda7874d5abbea9fda822c2d0d4d4ef76205f59fa743c4`. Сводный хеш тех же путей после реализации — `fb92b07899b80904704e99346e92f68ff36467a3a8553a14cdd58f88136d828a`. Защищённые пути проверены по содержимому. SHA-256 `REPORT.md` остался `9e22838cbeffe230542651d521d91b3cee2e82f75d670d76b346f0abff578542`, байтов Git index — `703f5ee0b25f991a3582af3b9f330834ca192cfef3329a615560010bd203ffdb`. HEAD, локальный origin/main и пустой staged diff сохранены. Содержимое workflow за пределами compose-smoke совпало с базой.

Финальный прогон Compose также подтвердил отказ при неверных правах непустого тома и сохранение этих метаданных после отказа, rollback при занятом TCP listener и ECONNREFUSED из контейнера PostgreSQL без socket mount при работающем контрольном подключении к frontend. Финальные прогоны Go race и make verify завершились с кодом 0.

## PROMPT-086 и PROMPT-087 — независимое ревью и исправления

Независимый вердикт PROMPT-086 — **CHANGES REQUIRED**. Руководитель принял R1–R5, сохранил DEC-049–056 и разрешил исправления в PROMPT-087. Для ERR-039 отдельно разрешены `backend/go.mod` и `backend/go.sum`. Исходные исторические результаты PROMPT-085 выше сохранены. PROMPT-087 предоставлен оригинальным вложением. Точный вариант модели, фактическое время всей задачи и стоимость неизвестны.

| Finding | Исходный дефект и адресная перепроверка | Статус |
|---|---|---|
| R1 / ERR-036, HIGH | В исходном runner обработчик выбрасывал исключение из `subprocess.run`; повторный сигнал мог сорвать уборку. Теперь обработчик сохраняет первый сигнал, команды работают в отдельных process groups, контроль цикла ограничивает TERM и KILL, ожидание и повторную инвентаризацию. F01–F05 подтвердили адресный TERM, INT, потомка, игнорирование TERM и второй сигнал во время cleanup. | FIXED / RE-REVIEW PENDING |
| R2 / ERR-037, HIGH | Исходный cleanup прерывался на первом исключении, а исключение из `finally` могло заменить первичную ошибку. Discovery проверяет ожидаемые имена и project labels, удаления проверяют полную принадлежность и выполняются независимо. Диагностика, восстановление, уборка и остаточный инвентарь фиксируются отдельно. F06–F12 и реальный Compose fault-injection подтвердили сохранение первичной причины, продолжение cleanup и сохранение чужого контрольного тома. | FIXED / RE-REVIEW PENDING |
| R3 / ERR-038, MEDIUM | Smoke использовал сокет PostgreSQL. Восстановлены точное `SELECT 1` через TCP loopback и отрицательный контроль. В исходной конфигурации оба прогона подтвердили, что первое правило `127.0.0.1 trust` принимает неверный пароль, хотя отдельная строка для других адресов использует SCRAM. Исходные прогоны завершились кодом 3 с сохранением результатов остальных transport checks. | OPEN — решение о тестовой инициализации ожидается |
| R4 / ERR-039, MEDIUM | Тест до правки принял `https://xn--a.test`. Добавлен строгий профиль `idna.ValidateForRegistration()` и точный Unicode → ASCII round-trip после проверки канонического ASCII. Минимальный dependency diff закрепил уже выбранный `x/net v0.64.0`, сохранил `x/text v0.45.0` и Go 1.27.4. Проверки допустимого A-label, повреждённых форм и прежних Origin прошли. | FIXED / RE-REVIEW PENDING |
| R5 / ERR-040, LOW | Старые пробники не доказывали первое монтирование на финальных образах. Два проекта заранее создали пустой том и отдельно запустили первый контейнер. Зафиксированы отсутствие второго контейнера, ID и RW/RO mount первого, метаданные до допуска второго, а также startup, restart и recreate. | FIXED / RE-REVIEW PENDING |

ERR-041, LOW, **CLOSED** по решению руководителя. Исходный лог PROMPT-085 сохранён как `ERR-041-PROMPT-085-original.log`. В нём зафиксирован `open() "/run/nginx.pid" failed (30: Read-only file system)`. ERR-042, LOW, **CLOSED** по решению руководителя. Исходный лог `ERR-042-PROMPT-085-original.log` фиксирует неверную обработку probe для обёрнутого EACCES; сам отказ DAC ожидаем. OBS-083 и OBS-084 остаются OPEN, OBS-088 остаётся MONITORING.

### Проверки и область изменения

- `scripts/test-transport.sh` — сигналы, cleanup, TCP SQL и оба первых mount. `backend/internal/config/config{,_test}.go`, `backend/go.mod`, `backend/go.sum` — IDNA с отдельным разрешением. `backend/internal/middleware/auth_test.go`, `backend/integration/postgres/auth_http_test.go` — реальный Unix ConnContext, отказ TCP spoofing, повторные Cookie/Origin/CSRF, невызов downstream, неизменная сессия и отсутствие refresh. Обновлён этот журнал.
- Darwin ARM64: race, Go tests и make verify завершились кодом 0. Изолированный PostgreSQL 17.12: make test-postgres завершился кодом 0. Извлечено 219 уникальных полных путей PASS из строк `--- PASS:`, включая родительские тесты отдельно по их полному имени; FAIL и SKIP отсутствуют. Исторический полный список из 219 имён недоступен. Равенство количества не подтверждает сохранность каждого имени. Изменённый Auth-тест сохранил прежние имена именованных сценариев.
- Linux ARM64: транспортные части обоих Compose-прогонов прошли. Backend первым — контейнер `0bdb89a4850fc3c1c380a94d8ded98f29e03b4962ad06e67243cb61207b5f6af` с RW. Frontend первым — `bfebb8216d0b9d628e69078c69f0b4616f68bda2ba3c4b47fa09a8b1a1d7a7c5` с RO. Метаданные каталога, сокета и lock соответственно `65532:65531:2750`, `65532:65531:660` и `65532:65531:600`. Проверены группы workers, DAC EACCES, RO EROFS и положительный RW-контроль на всех трёх стадиях. Некорректный непустой том сохранил исходный неверный mode после отказа.
- Linux AMD64 cross-build завершился кодом 0. Нативное выполнение остаётся NOT VERIFIED до CI. Полный AC-API-001 и релизное обновление v1 → v2 остаются NOT VERIFIED.
- В реальном частичном Compose-проекте основная операция вернула 1 с сообщением «service db is not running». Cleanup обработал контейнер, сеть и socket volume. В первой уборке сохранились только контрольный том с неподходящей меткой и собственный том с инъекцией отказа удаления. После отдельной проверки меток оба тестовых тома удалены, финальный инвентарь пуст. Первый эксперимент с неподдерживаемым `compose create --no-deps` сохранился с кодом 1 отдельно от успешного повторного запуска.
- F01–F12, команды, статусы, PID и группы, первичные логи и именованный набор PostgreSQL сохранены в `/Users/bw/ai-personal-finance-evidence/TASK-009.2.1/PROMPT-087.8GFPGoa6/`. Отмена Docker CLI сама по себе не подтверждает отмену операции в daemon. После SIGKILL самого runner cleanup не гарантирован.

### Самопроверка

C01–C05 — PASS в пределах адресных инъекций и проверки владения. C06 — FAIL для отрицательного контроля исходной конфигурации; позитивный TCP результат равен 1. C07–C10 — PASS. C11 проверяется по первичным логам и manifest, сравнение PostgreSQL по историческому множеству ограничено отсутствием исходного списка. C12 проверяется по индивидуальным SHA-256 исходных 100 путей и разрешённой дельте. Алгоритм агрегации reviewer недоступен, поэтому его агрегат не сравнивался с суммой другой методики.

T01–T10 и локальная часть T11 подтверждены адресными проверками в указанных границах. T12 учитывает нерешённый C06. T13 — RE-REVIEW PENDING, T14 и T15 — PENDING. Итог verify-task — NOT VERIFIED до закрытия открытого критерия и независимых проверок.

### Итоговая сверка PROMPT-087

Preflight подтвердил ветку `main`, оба SHA `d056e3de98249646ca26e330a0837503e1f935cd`, 13 изменённых и 9 новых путей задачи, единственную пользовательскую unstaged-правку и пустой staged diff. Сохранены индивидуальные SHA-256 всех 100 исходных файлов. Агрегат reviewer `5d76861685d968df07d0c58679084a4835ba7bdf5ac02fd9d46e5e9422516491` оставлен как предоставленное свидетельство. Его алгоритм не предоставлен. SHA-256 `REPORT.md` и Git index совпали с preflight. По индивидуальным дайджестам изменились только шесть путей первоначального scope исправлений и два явно разрешённых манифеста Go. Новых путей к совокупной задаче не добавлено. Пробельные проверки и проверка untracked файлов прошли. C12 — PASS.

C11 — PASS по сохранности первичных материалов и проверке manifest, при указанном ограничении исторического множества PostgreSQL. Из 219 уникальных PASS 1 корневой тест, 17 промежуточных и 201 листовой. OBS-089 — EVIDENCE COLLECTED / REVIEW PENDING. Отдельно сохранены первоначальные ошибки и повторные прогоны, включая статусы Compose 3 при loopback trust. Запрошено решение об isolated-only `POSTGRES_INITDB_ARGS`; политика основного Compose и PostgreSQL integration runner сохранены.

Итог: PARTIAL FIXES COMPLETE / APPROVAL REQUIRED. ERR-038 остаётся открытой до решения по отрицательному TCP контролю. Коммит, публикация и удалённый CI ожидают разрешения.

## PROMPT-088 — завершение ERR-038

15 декабря 2026 г., Europe/Moscow. Codex на базе GPT-6. Оригинал PROMPT-088 предоставлен во вложении. Руководитель принял итог PROMPT-087 частично: ERR-036, ERR-037, ERR-039 и ERR-040 — FIXED / RE-REVIEW PENDING, ERR-038 — OPEN, C06 — FAIL. Исторический FAIL вызван первым правилом `host 127.0.0.1 trust`: неверный пароль принимался даже при наличии последующего общего правила SCRAM. Исторические результаты и файлы PROMPT-087 сохранены.

DEC-057 — отдельное согласование руководителя из PROMPT-087 на `go.mod` и `go.sum` для строгого IDNA с закреплением выбранной версии `x/net v0.64.0`. DEC-058 — решение руководителя применять `POSTGRES_INITDB_ARGS="--auth-host=scram-sha-256 --auth-local=trust"` только в одноразовом transport runner при инициализации нового пустого PostgreSQL volume.

Runner по умолчанию последовательно запускает два уникальных Compose-проекта. Первый выполняет исходный deployment smoke с обычным `compose up`, прежней политикой PostgreSQL и только изоляционными переопределениями. Второй создаёт новый том, наблюдает его пустоту через read-only mount с отключённым копированием и запускает SCRAM и полный transport regression. До старта проверяются конфигурация проекта, имена и типы томов, отсутствие коллизий, перечень переменных PostgreSQL и область действия `POSTGRES_INITDB_ARGS`. В CI обе проверки выполняет существующий вызов runner. Workflow не изменён.

| Проверка | Результат |
|---|---|
| P01 | PASS. Новый пустой том и PostgreSQL healthy в обоих SCRAM-проектах. |
| P02 | PASS. Ошибок разбора HBA нет. Для обычного SQL подключения пользователя `finance` к базе `finance` с `127.0.0.1` первым подходит правило №2. |
| P03 | PASS. Первое правило использует `scram-sha-256`. |
| P04 | PASS. Верный пароль по TCP, точный `SELECT 1` → `1`. |
| P05 | PASS. Неверный пароль отклонён с `password authentication failed`. |
| P06 | PASS. Без пароля клиент получил `fe_sendauth: no password supplied`. Среда libpq очищена, интерактивный запрос отключён, password/service files явно исключены. Libpq игнорирует `/dev/null` как password file и при диагностике предупреждает, что это не обычный файл. |
| P07 | PASS. Unix socket принимает запрос без пароля и возвращает `1`. |
| P08 | PASS. Повторный TCP-запрос с верным паролем возвращает `1`. |
| P09 | PASS. `db-init exited/0`, backend healthy под тестовой SCRAM-политикой. |
| P10 | PASS. `compose.yaml` совпал по SHA-256 с PROMPT-087. Исходный профиль успешно прошёл отдельный изолированный deployment smoke. |

Исходный smoke подтвердил HTML, точный публичный health JSON, `db-init exited/0`, readiness и TCP `SELECT 1`. Этот профиль подтверждает TCP connectivity. В SCRAM-профиле оба порядка первого mount подтверждены с идентификаторами первого контейнера и образа, проверками startup/restart/recreate, метаданными каталога, сокета и lock, группами workers, DAC, RO и RW. Сохранены тестовая строка и Goose history. Default runner — код 0, 71 с; frontend-first SCRAM — код 0, 52 с.

F01–F12 — PASS, код harness 0, 3 с. Реальный Compose fault-injection — PASS, код harness 0, 4 с: сохранена первичная причина, независимые ресурсы удалены, контрольный чужой объект сохранён до отдельной подтверждённой уборки. Отдельная инъекция в P04 вернула ожидаемый код 1 и `password authentication failed`, итоговый инвентарь пуст. Все docker-команды и SQL controls внутри runner проходят через тот же ограниченный по времени механизм управления дочерними процессами. Очистка после SIGKILL самого runner не гарантируется.

`make verify` выполнен на финальном состоянии, код 0. Go unit, race, PostgreSQL integration и AMD64 cross-build подтверждены повторным использованием первичных доказательств PROMPT-087, поскольку все Go-файлы и зависимости совпали по SHA-256. В PostgreSQL suite 219 полных уникальных имён PASS: 1 корневое, 17 промежуточных, 201 листовое; FAIL 0, SKIP 0. Историческое сравнение имён остаётся NOT VERIFIED. Linux AMD64 native runtime, полный AC-API-001 и релизное обновление v1 → v2 остаются NOT VERIFIED.

Доказательства: `/Users/bw/ai-personal-finance-evidence/TASK-009.2.1/PROMPT-088.xB3vr1HX/`. Фактические безопасные параметры effective config записаны до старта; отдельно сохранены полные редактированные реконструкции config с именами тех же проектов. Оба manifests проверены. Изменены только `scripts/test-transport.sh` и этот журнал. Preflight и итоговая сверка подтвердили 100 индивидуально проверенных путей, согласованный совокупный scope 24 файлов, неизменные HEAD и origin/main `d056e3de98249646ca26e330a0837503e1f935cd`, `REPORT.md` и Git index. Staged diff пуст, проверки пробелов прошли.

C01–C12 — PASS в пределах описанных локальных доказательств. T01–T12 — PASS в локальных границах. T13 — RE-REVIEW PENDING, T14/T15 — PENDING. Вердикт verify-task — NOT VERIFIED до независимой и публикационной проверки. ERR-036–040 — FIXED / RE-REVIEW PENDING; ERR-041/042 — CLOSED по решению руководителя. OBS-083/084 — OPEN / LOCALLY VERIFIED, OBS-088 — MONITORING, OBS-089 — EVIDENCE COLLECTED / REVIEW PENDING.

## PROMPT-089 и PROMPT-090 — приоритет завершённой команды

15 декабря 2026 г., Europe/Moscow. Codex на базе GPT-6. Оригинал PROMPT-090 предоставлен во вложении. Руководитель принял независимый вердикт PROMPT-089: **CHANGES REQUIRED**, C05 и T13 — **FAIL**. ERR-037–042 — **CLOSED**, ERR-036 — **PARTIALLY RESOLVED**. Остаточное замечание — **ERR-036-R1, MEDIUM**. Это уточнение существующих DEC-056 и ERR-036. Новый глобальный ERR не назначался.

Preflight подтвердил `main`, HEAD и локальный `origin/main` на `d056e3de98249646ca26e330a0837503e1f935cd`, 15 изменённых и 9 новых файлов задачи, исходную пользовательскую unstaged-правку `REPORT.md` и пустой staged diff. Все 100 индивидуальных SHA-256 совпали с PROMPT-088. Сверены предыдущие manifests, 65 и 34 файла соответственно.

### ERR-036-R1

В исходном runner `execute()` проверял сохранённый сигнал после получения обоих потоков и кода завершения из `communicate()`. Отработавшая команда с кодом 23 могла потерять статус и диагностику до входа в `run()`. Внешний пробник обернул только `communicate()` в отдельном тестовом процессе. После реального выхода дочерней команды он подтвердил код и уникальные stdout/stderr, адресовал сигнал родительскому процессу, дождался выполнения Python signal handler и только тогда вернул результат обёртки. До правки TERM заменял 23 на 143, INT — на 130; в диагностике runner оставался только сигнал.

`execute()` теперь передаёт тройку завершённой команды без промежуточного прерывания. `run()` сначала классифицирует ненулевой результат и сохраняет stdout/stderr, успешное завершение проверяет на отложенный сигнал перед продолжением. Код сборки временного Go-пробника идёт через тот же путь. При ожидаемом отказе вызывающий код проверяет конкретную причину, а отложенный сигнал останавливает следующую основную команду. Необработанный отказ сохраняет stdout и диагностический stderr; stdout конфигурации и inspect остаётся защищённым от автоматического вывода. Протокол TERM/KILL для работающей команды, deadline, обслуживание cleanup и правила владения ресурсами сохранены.

| Контроль | До | После |
|---|---|---|
| F13/F14, обязательный 23 + TERM/INT | 143/130, первичная диагностика потеряна | 23/23, оба маркера сохранены, cleanup выполнен |
| F15/F16, успех + TERM/INT | 143/130 | 143/130, следующая команда не запускалась, cleanup выполнен |
| F17, обязательный 23 + TERM/INT + сбой cleanup | 143/130, первичная диагностика потеряна | 23/23, первичная и вторичная диагностика различимы |
| F18, ожидаемый ненулевой без сигнала | 0, ожидаемый результат проверен | 0, ожидаемый результат проверен |
| F19, ожидаемый ненулевой + TERM/INT | 143/130, вызывающая проверка не получала результата | 143/130, ожидаемый отказ проверен до остановки, следующая команда не запускалась |
| F20, обязательный 23 без сигнала | 23, stderr доступен, stdout не выводился | 23, оба маркера выведены, cleanup выполнен |

F01–F12 и F13–F20 прошли. Пробник записал PID дочернего и родительского процессов, группу, точку доставки сигнала, первичные потоки, завершение cleanup и отсутствие оставшегося дочернего процесса. Отдельный Compose fault-injection и адресный отказ SCRAM P04 проверяют тот же контракт на одноразовых проектах. Исходные результаты до правки сохранены в новом каталоге PROMPT-090.

Повторная проверка: F01–F12 — код harness 0, 3 с; F13–F20 после правки — код 0, 1 с; реальный Compose fault-injection — код 0, 4 с. При адресном SCRAM P04 получен ожидаемый код 1 с `password authentication failed`, инвентарь после очистки пуст. Default transport runner — код 0, 46 с; frontend-first — код 0, 32 с. Подтверждены отдельный исходный deployment smoke, P01–P10, оба порядка первого mount, startup/restart/recreate, DAC/RO/RW, сохранность строки и Goose history. Независимая итоговая инвентаризация тестовых контейнеров, сетей, томов и тегов не обнаружила остатков.

`make verify` выполнен на финальном состоянии, код 0. Go unit как часть verify выполнен повторно. Для отдельного Go unit, race, PostgreSQL integration и AMD64 cross-build сохранены первичные результаты PROMPT-087 после проверки неизменности всех относящихся файлов и зависимостей. PostgreSQL: 219 уникальных именованных PASS, включая 1 корневой, 17 промежуточных и 201 листовой, FAIL 0, SKIP 0. Исторический список имён недоступен. Linux AMD64 native runtime, полный AC-API-001, релизное обновление v1 → v2 и историческое сравнение имён остаются NOT VERIFIED.

Решения руководителя по наблюдениям: OBS-083 и OBS-084 — ARM64 VERIFIED / AMD64 PENDING; OBS-088 — MONITORING; OBS-089 — CLOSED WITH HISTORICAL LIMITATION, полный первичный комплект PROMPT-085 недоступен; OBS-090 — LOW / MONITORING. Два build deadlines по 600 с могут исчерпать 20 минут compose-smoke до runtime checks и cleanup. В PROMPT-088 локальный default занял 71 с, frontend-first — 52 с. Достаточность бюджета AMD64 CI остаётся NOT VERIFIED. Таймауты и CI не менялись.

Доказательства — `/Users/bw/ai-personal-finance-evidence/TASK-009.2.1/PROMPT-090.SFklEoHo/`. Проверены все три manifests. По индивидуальным SHA-256 изменились только runner и этот журнал. Совокупный scope остался 24 файла, HEAD и локальный origin/main прежние, SHA-256 `REPORT.md` и байтов Git index совпали, staged diff пуст. Проверки пробелов прошли.

C01–C12 — PASS в пределах локальных доказательств, C05 перепроверен адресно. T01–T12 — PASS в локальных границах. T13 — RE-REVIEW PENDING, T14/T15 — PENDING. ERR-036 — FIXED / RE-REVIEW PENDING, ERR-037–042 — CLOSED по решению руководителя. Итог verify-task — NOT VERIFIED до независимой и публикационной проверки. Коммит, публикация и удалённый CI не выполнялись.

## PROMPT-091 и PROMPT-092 — итоговая приёмка перед публикацией

15 декабря 2026 г., Europe/Moscow. Codex на базе GPT-6. PROMPT-092 предоставлен во вложении. Руководитель принял независимый вердикт PROMPT-091 **APPROVED — PUBLICATION PENDING**. Reviewer проверил фактический код и первичные материалы, репозиторий и доказательства не изменял, runtime-проверок не запускал. Новых обязательных findings нет. Исторические вердикты PROMPT-086 и PROMPT-089 **CHANGES REQUIRED**, исходный FAIL C06 и FAIL C05/T13 сохранены в предыдущих разделах.

### Итоговая сверка решений

| Решение | Фактическая реализация |
|---|---|
| DEC-049 | Project-scoped volume в `/run`, одинаковая подготовка вложенного каталога в backend и frontend образах. |
| DEC-050 | Выделенная группа 65531, каталог `65532:65531` с mode `2750`, сокет `0660`, lock `0600`. Backend RW, Nginx RO, у worker есть дополнительная группа. |
| DEC-051 | Lifetime flock, безопасное распознавание stale socket, очистка своего inode, rollback при отказе второго listener и общий бюджет остановки. |
| DEC-052 | Независимые Unix HTTP server и TCP health listener на `127.0.0.1:8080`. |
| DEC-053 | Private ConnContext marker доверяет Unix transport. Nginx перезаписывает X-Real-IP, удаляет согласованные forwarded headers и проксирует API и Swagger через Unix. |
| DEC-054 | Канонический public Origin проверяется буквально. Secure cookie определяется доверенной схемой конфигурации. |
| DEC-055 | Private verified session context после lookup, read-only accessors и проверка CSRF по существующей модели. |
| DEC-056 | Изолированный transport runner, доказательство Swagger routing через echo и подключение к существующему compose-smoke. Результат завершённой обязательной команды сохраняет приоритет перед отложенным сигналом и ошибкой cleanup. |
| DEC-057 | Строгий IDNA round-trip с прямой зависимостью `golang.org/x/net v0.64.0`. |
| DEC-058 | Original deployment smoke сохраняет исходную политику. SCRAM regression использует отдельный новый пустой PostgreSQL volume с `--auth-host=scram-sha-256 --auth-local=trust`. |

### Итоговые ошибки и наблюдения

| Запись | Итог после независимой приёмки |
|---|---|
| ERR-036, HIGH | **CLOSED** по решению руководителя. PROMPT-087 устранил зависание дочерней группы и прерывание cleanup. Остаточный ERR-036-R1, MEDIUM, из PROMPT-089 — **RESOLVED** в PROMPT-090. Детерминированный барьер показал замену первичного 23 на 143/130 до исправления и сохранение 23, stdout/stderr и cleanup после. PROMPT-091 принял F01–F20. |
| ERR-037, HIGH | **CLOSED**. PROMPT-087 разделил диагностику, восстановление и cleanup; отказ отдельной операции больше не прерывает обработку остальных ресурсов. F06–F12 и реальный Compose fault-injection подтвердили сохранение первичной причины и чужого тестового объекта. Закрытие подтверждено PROMPT-089. |
| ERR-038, MEDIUM | **CLOSED**. PROMPT-087 восстановил TCP SELECT 1 и воспроизвёл принятие неверного пароля при loopback trust. PROMPT-088 разделил original smoke и SCRAM regression по DEC-058. P01–P10 прошли. Закрытие подтверждено PROMPT-089. |
| ERR-039, MEDIUM | **CLOSED**. PROMPT-087 воспроизвёл принятие `xn--a.test` и устранил его строгим IDNA round-trip. Валидный A-label принимается. Закрытие подтверждено PROMPT-089. |
| ERR-040, LOW | **CLOSED**. PROMPT-087 подтвердил оба первых mount на финальных образах, DAC, RO/RW и метаданные при startup/restart/recreate. Закрытие подтверждено PROMPT-089. |
| ERR-041, LOW | **CLOSED** по решению руководителя. В PROMPT-085 выявлен отказ записи PID на RO `/run`, PID перенесён в `/tmp`. Исходный журнал и повторная проверка сохранены. |
| ERR-042, LOW | **CLOSED** по решению руководителя. В PROMPT-085 исправлена проверка обёрнутого EACCES в DAC-пробнике. Исходный журнал и успешный повтор сохранены. |

OBS-083 и OBS-084 — **ARM64 VERIFIED / AMD64 PENDING**. OBS-088 — **MONITORING**. OBS-089 — **CLOSED WITH HISTORICAL LIMITATION**, полный первоначальный комплект PROMPT-085 недоступен. OBS-090 — **LOW / MONITORING**: Бюджет GitHub Actions runner отдельно не проверялся; два build deadlines по 600 с могут исчерпать общий 20-минутный бюджет до runtime и cleanup. Таймауты сохранены.

### Доказательства и публикационные критерии

Проверены [PROMPT-087, 65 файлов](/Users/bw/ai-personal-finance-evidence/TASK-009.2.1/PROMPT-087.8GFPGoa6/MANIFEST.sha256), [PROMPT-088, 34 файла](/Users/bw/ai-personal-finance-evidence/TASK-009.2.1/PROMPT-088.xB3vr1HX/MANIFEST.sha256) и [PROMPT-090, 40 файлов](/Users/bw/ai-personal-finance-evidence/TASK-009.2.1/PROMPT-090.SFklEoHo/MANIFEST.sha256). Всего 139 записей manifest. История включает [FAIL loopback trust](/Users/bw/ai-personal-finance-evidence/TASK-009.2.1/PROMPT-087.8GFPGoa6/compose-backend-r2.stderr), [воспроизведение ERR-036-R1](/Users/bw/ai-personal-finance-evidence/TASK-009.2.1/PROMPT-090.SFklEoHo/barrier-before.stdout) и [проверку исправления](/Users/bw/ai-personal-finance-evidence/TASK-009.2.1/PROMPT-090.SFklEoHo/barrier-after.stdout).

F01–F20, P01–P10, C01–C12 и T01–T13 — **PASS** в границах принятых доказательств. T14 — автоматический pre-commit текущего изменения, **PENDING**. T15 — удалённый CI текущего изменения, **PENDING**. В PROMPT-090 повторены F01–F20, Compose и authentication fault-injection, оба Linux ARM64 transport runtime, `make verify` и входящие в него тесты, включая Vitest 4 PASS. Отдельные Go unit, race, PostgreSQL integration и Linux AMD64 cross-build использованы из PROMPT-087 после сверки неизменности проверенных файлов. PostgreSQL integration — 219 уникальных именованных PASS: 1 корневой, 17 промежуточных, 201 листовой, FAIL 0, SKIP 0. На этапе финализации runtime не запускался.

Нативный Linux AMD64 runtime, полный AC-API-001, релизное обновление v1 → v2, историческое сравнение полного множества PostgreSQL test names и достаточность общего 20-минутного бюджета compose-smoke — **NOT VERIFIED**. Итог verify-task — **NOT VERIFIED** исключительно по T14/T15. SHA коммита задачи появится после публикационных действий руководителя.

Preflight PROMPT-092 подтвердил `main`, HEAD и локальный `origin/main` на `d056e3de98249646ca26e330a0837503e1f935cd`, ожидаемую пользовательскую правку `REPORT.md`, пустой staged diff и совпадение всех 100 индивидуальных SHA-256 с PROMPT-090. Итоговый diff PROMPT-092 затрагивает только этот журнал. Остальные 99 путей и байты Git index совпадают с preflight. Совокупный scope — 24 файла, 15 изменённых и 9 новых. Проверки пробелов пройдены. Коммит и push выполняет руководитель. Предложенное сообщение — `feat(auth): add trusted Unix transport and security middleware`.

**READY FOR COMMIT / PUBLICATION PENDING.**
