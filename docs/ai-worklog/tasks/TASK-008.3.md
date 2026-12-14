# TASK-008.3 — постоянные интеграционные тесты PostgreSQL

*Материал подготовлен AI.*

14.12.2026, Europe/Moscow. Codex, агент на базе GPT-6. Точный вариант модели, фактическое время всей задачи и стоимость неизвестны. Цель — воспроизводимая проверка PostgreSQL 17.12 и Goose v3.26.0 без подключения к пользовательской БД. Оригиналы PROMPT-058 и PROMPT-059 предоставлены автором во вложениях. PROMPT-058 сравнил Testcontainers, выделенный PostgreSQL с pgx и SQL/Bash. PROMPT-059 утвердил выделенный PostgreSQL и решения DEC-026–031, уточнения OBS-058–063 и область из 10 файлов.

Исходные main и локальный origin/main — `d02ee1b1bab620dcd8d9b864b9788c060551a206`. Утверждённая спецификация — `54290ded5ee0d03d77c8be2d3610ea0c51c1653d`. Index пуст. Единственное пользовательское изменение — REPORT.md. Хук настроен на `.githooks`. Исходные SHA-256 и Docker-снимок сохранены в `/private/tmp/task0083.g8qySOYB`.

## Закрытие TASK-008.2

По PROMPT-058/059 задача CLOSED. Коммит `d02ee1b1bab620dcd8d9b864b9788c060551a206` (`feat: integrate Goose migrations and db-init startup`), 14 файлов, 613 добавлений, 20 удалений. Pre-commit PASS после подготовки локального Go module cache. Первоначальный отказ при GOPROXY=off связан с холодным кешем Goose. Push SUCCESS. CI run 49262975245, verify SUCCESS 68 с, compose-smoke SUCCESS 61 с. HEAD совпадает с локальным origin/main, REPORT.md остался пользовательским unstaged-изменением.

## Бюджеты до первого прогона

Docker preflight — 5–10 с на команду, загрузка образа при отсутствии — 120 с, create — 25 с, start — 15 с, readiness — 40 с с ограничением отдельной пробы 4 с, регистрация маркера — 8 с. Подключение и проверка соединения — 5 с, серверный предел SQL — 25 с. Наблюдение банковской и DDL-блокировок — до 8 с, Goose — до 12 с на подтверждение попыток и до 30 с на весь конкурентный вызов. Ожидание cleanup pgx — до 16 с. Go suite — 3 мин, внешний предел с подготовкой Go — 215 с. Docker inspect/list при очистке — до 5 с на команду, удаление — до 10 с на ресурс. Job CI — 10 мин.

## Реализация и трассировка

| Файл | Назначение |
|---|---|
| `backend/integration/postgres/suite_test.go` | Tagged-пакет, приватное подключение, проверка сервера на каждом физическом соединении, фабрика одноразовых БД и типизированная SQL-диагностика |
| `backend/integration/postgres/migration_test.go` | M01–M05, снимки каталога и истории Goose до дальнейших изменений |
| `backend/integration/postgres/invariants_test.go` | Поведение 11 таблиц, граничные даты и точные суммы |
| `backend/integration/postgres/concurrency_test.go` | Банковский ключ при commit и rollback, конкурентный Goose, отмена заблокированного DDL |
| `backend/integration/postgres/compose.yaml` | Отдельный экземпляр PostgreSQL 17.12 с тем же закреплённым образом, tmpfs, метками и динамическим loopback-портом |
| `scripts/test-postgres.sh` | Preflight, старт, подтверждение принадлежности, переносимый watchdog, Go JSON и адресная очистка |
| `Makefile` | Цель `test-postgres` |
| `.github/workflows/ci.yml` | Отдельный job `postgres-integration` на Ubuntu 24.04, Go 1.27.5, cache по go.sum, прежние pins и permissions |
| `README.md` | Локальный запуск, подготовка кеша и диагностика очистки |
| `docs/ai-worklog/tasks/TASK-008.3.md` | Трассировка, фактические результаты и ограничения |

- DEC-026–031 и NFR-TEST-001 / AC-PROCESS-001. Раннер вызывает существующий Go toolchain и использует существующие pgx и Goose. Та же цель запускается в локальном окружении и CI.
- AC-DEPLOY-001, SQL-часть. Goose Provider выполняет неизменённую встроенную миграцию в M01, M02, M04 и M05. M03 подставляет копию в памяти с `22012` после последнего DDL Up. Проверки версии и структуры выполняются до восстановления.
- AC-DB-001–002, AC-AUTH-001–002, AC-ACCOUNT-001, AC-CATEGORY-001, AC-IMPORT-001–004, AC-TXN-001–002, AC-TRANSFER-002–003, AC-BUDGET-001, AC-SEED-001, AC-MONEY-001, AC-API-002. SQL-часть включает PK/UNIQUE/NOT NULL/CHECK, внешние ключи, каскады, принадлежность, банковскую идентичность, точность и календарные границы.
- AC-AGENT-001 и scope. Неизменность исходной SQL-миграции, спецификации, пользовательских данных и манифестов проверяется независимо от выполнения SQL. Автоматический pre-commit будет проверен руководителем при разрешённом коммите.

Согласованность знака и категории, запрет новых архивных ссылок, соответствие даты партии, предел 366 дней, парсинг/нормализация CSV и алгоритм occurrence_no остаются сервисными проверками. Ровно два участника, одинаковый модуль, разные счета, допустимая разница дат, активность сторон, сервисная атомарность, блокировки и повторное чтение в READ COMMITTED проверяются с появлением путей записи. Месячные отчёты и бюджеты относятся к TASK-013, релизное обновление — к TASK-021. Исторический прокси ERR-015 и матрица сигналов db-init сохраняются в материалах TASK-008.2.

## Сопоставление 123 исторических проверок

Исходники и наблюдаемые метки взяты из `invariants.sql`, `invariants.log` и `concurrency.log` в `/private/tmp/task-008.1.v4HfFVND`. Копия находится в постоянном архиве из TASK-008.1. Пути ниже — имена Go-тестов и их именованных утверждений.

| Историческая метка | Статус | Постоянное покрытие |
|---|---|---|
| user email duplicate | COVERED | `users_and_sessions/user_email_duplicate` в `TestPostgres/sql_invariants` |
| email invalid 0 | COVERED | `users_and_sessions/email_invalid_0` в `TestPostgres/sql_invariants` |
| email invalid 1 | COVERED | `users_and_sessions/email_invalid_1` в `TestPostgres/sql_invariants` |
| email invalid 2 | COVERED | `users_and_sessions/email_invalid_2` в `TestPostgres/sql_invariants` |
| email NULL | COVERED | `users_and_sessions/email_NULL` в `TestPostgres/sql_invariants` |
| two valid users | COVERED | `users_and_sessions/two_valid_users` в `TestPostgres/sql_invariants` |
| session duplicate | COVERED | `users_and_sessions/session_duplicate` в `TestPostgres/sql_invariants` |
| session hash length | COVERED | `users_and_sessions/session_hash_length` в `TestPostgres/sql_invariants` |
| session csrf length | COVERED | `users_and_sessions/session_csrf_length` в `TestPostgres/sql_invariants` |
| session csrf NULL | COVERED | `users_and_sessions/session_csrf_NULL` в `TestPostgres/sql_invariants` |
| session expiry | COVERED | `users_and_sessions/session_expiry` в `TestPostgres/sql_invariants` |
| session missing owner | COVERED | `users_and_sessions/session_missing_owner` в `TestPostgres/sql_invariants` |
| accounts and categories accepted | COVERED | `accounts_and_categories/accounts_and_categories_accepted` в `TestPostgres/sql_invariants` |
| account blank | COVERED | `accounts_and_categories/account_blank` в `TestPostgres/sql_invariants` |
| account currency | COVERED | `accounts_and_categories/account_currency` в `TestPostgres/sql_invariants` |
| account missing owner | COVERED | `accounts_and_categories/account_missing_owner` в `TestPostgres/sql_invariants` |
| category blank | COVERED | `accounts_and_categories/category_blank` в `TestPostgres/sql_invariants` |
| category kind invalid | COVERED | `accounts_and_categories/category_kind_invalid` в `TestPostgres/sql_invariants` |
| category kind immutable | COVERED | `accounts_and_categories/category_kind_immutable` в `TestPostgres/sql_invariants` |
| valid empty and repeat batches | COVERED | `import_batches/valid_empty_and_repeat_batches` в `TestPostgres/sql_invariants` |
| batch foreign account | COVERED | `import_batches/batch_foreign_account` в `TestPostgres/sql_invariants` |
| batch missing account | COVERED | `import_batches/batch_missing_account` в `TestPostgres/sql_invariants` |
| reversed import period | COVERED | `import_batches/reversed_import_period` в `TestPostgres/sql_invariants` |
| infinite import period | COVERED | `import_batches/infinite_import_period` в `TestPostgres/sql_invariants` |
| negative added | COVERED | `import_batches/negative_added` в `TestPostgres/sql_invariants` |
| negative known | COVERED | `import_batches/negative_known` в `TestPostgres/sql_invariants` |
| NULL batch date | COVERED | `import_batches/NULL_batch_date` в `TestPostgres/sql_invariants` |
| foreign transaction account | COVERED | `transaction_shape/foreign_transaction_account` в `TestPostgres/sql_invariants` |
| missing transaction account | COVERED | `transaction_shape/missing_transaction_account` в `TestPostgres/sql_invariants` |
| foreign transaction category | COVERED | `transaction_shape/foreign_transaction_category` в `TestPostgres/sql_invariants` |
| missing transaction category | COVERED | `transaction_shape/missing_transaction_category` в `TestPostgres/sql_invariants` |
| foreign transaction batch | COVERED | `transaction_shape/foreign_transaction_batch` в `TestPostgres/sql_invariants` |
| missing transaction batch | COVERED | `transaction_shape/missing_transaction_batch` в `TestPostgres/sql_invariants` |
| wrong account batch same owner | COVERED | `transaction_shape/wrong_account_batch_same_owner` в `TestPostgres/sql_invariants` |
| unknown source | COVERED | `transaction_shape/unknown_source` в `TestPostgres/sql_invariants` |
| NULL source | COVERED | `transaction_shape/NULL_source` в `TestPostgres/sql_invariants` |
| NULL owner | COVERED | `transaction_shape/NULL_owner` в `TestPostgres/sql_invariants` |
| bank NULL batch | COVERED | `transaction_shape/bank_NULL_batch` в `TestPostgres/sql_invariants` |
| bank NULL occurrence | COVERED | `transaction_shape/bank_NULL_occurrence` в `TestPostgres/sql_invariants` |
| bank both fields NULL | COVERED | `transaction_shape/bank_both_fields_NULL` в `TestPostgres/sql_invariants` |
| bank zero occurrence | COVERED | `transaction_shape/bank_zero_occurrence` в `TestPostgres/sql_invariants` |
| bank negative occurrence | COVERED | `transaction_shape/bank_negative_occurrence` в `TestPostgres/sql_invariants` |
| manual with batch | COVERED | `transaction_shape/manual_with_batch` в `TestPostgres/sql_invariants` |
| manual with occurrence | COVERED | `transaction_shape/manual_with_occurrence` в `TestPostgres/sql_invariants` |
| manual with deleted_at | COVERED | `transaction_shape/manual_with_deleted_at` в `TestPostgres/sql_invariants` |
| two identical bank purchases | COVERED | `bank_identity/two_identical_bank_purchases` в `TestPostgres/sql_invariants` |
| duplicate in other batch | COVERED | `bank_identity/duplicate_in_other_batch` в `TestPostgres/sql_invariants` |
| 513 ASCII bytes | COVERED | `bank_identity/513_ASCII_bytes` в `TestPostgres/sql_invariants` |
| 513 UTF8 bytes | COVERED | `bank_identity/513_UTF8_bytes` в `TestPostgres/sql_invariants` |
| LF key after test CRLF conversion | COVERED | `bank_identity/LF_key_after_test_CRLF_conversion` в `TestPostgres/sql_invariants` |
| C byte comparison and max key | COVERED | `bank_identity/C_byte_comparison_and_max_key` в `TestPostgres/sql_invariants` |
| protected id | COVERED | `bank_identity/protected_id` в `TestPostgres/sql_invariants` |
| protected user_id | COVERED | `bank_identity/protected_user_id` в `TestPostgres/sql_invariants` |
| protected account_id | COVERED | `bank_identity/protected_account_id` в `TestPostgres/sql_invariants` |
| protected operation_date | COVERED | `bank_identity/protected_operation_date` в `TestPostgres/sql_invariants` |
| protected amount_minor | COVERED | `bank_identity/protected_amount_minor` в `TestPostgres/sql_invariants` |
| protected description | COVERED | `bank_identity/protected_description` в `TestPostgres/sql_invariants` |
| protected import_batch_id | COVERED | `bank_identity/protected_import_batch_id` в `TestPostgres/sql_invariants` |
| protected occurrence_no | COVERED | `bank_identity/protected_occurrence_no` в `TestPostgres/sql_invariants` |
| bank to manual with valid manual shape | COVERED | `bank_identity/bank_to_manual_with_valid_manual_shape` в `TestPostgres/sql_invariants` |
| manual to bank with valid bank shape | COVERED | `bank_identity/manual_to_bank_with_valid_bank_shape` в `TestPostgres/sql_invariants` |
| physical bank deletion | COVERED | `bank_identity/physical_bank_deletion` в `TestPostgres/sql_invariants` |
| valid bank category note and unchanged identity | COVERED | `bank_identity/valid_bank_category_note_and_unchanged_identity` в `TestPostgres/sql_invariants` |
| archive preserves links | COVERED | `bank_identity/archive_preserves_links` в `TestPostgres/sql_invariants` |
| duplicate after soft deletion | COVERED | `bank_identity/duplicate_after_soft_deletion` в `TestPostgres/sql_invariants` |
| restore bank transaction | COVERED | `bank_identity/restore_bank_transaction` в `TestPostgres/sql_invariants` |
| replace deleted timestamp | COVERED | `bank_identity/replace_deleted_timestamp` в `TestPostgres/sql_invariants` |
| reconciliation sees unchanged deleted row | COVERED | `bank_identity/reconciliation_sees_unchanged_deleted_row` в `TestPostgres/sql_invariants` |
| invalid transfer side | COVERED | `transfers/invalid_transfer_side` в `TestPostgres/sql_invariants` |
| foreign transfer header | COVERED | `transfers/foreign_transfer_header` в `TestPostgres/sql_invariants` |
| unknown transfer header | COVERED | `transfers/unknown_transfer_header` в `TestPostgres/sql_invariants` |
| foreign transfer transaction | COVERED | `transfers/foreign_transfer_transaction` в `TestPostgres/sql_invariants` |
| unknown transfer transaction | COVERED | `transfers/unknown_transfer_transaction` в `TestPostgres/sql_invariants` |
| valid transfer pair | COVERED | `transfers/valid_transfer_pair` в `TestPostgres/sql_invariants` |
| duplicate side | COVERED | `transfers/duplicate_side` в `TestPostgres/sql_invariants` |
| double participation | COVERED | `transfers/double_participation` в `TestPostgres/sql_invariants` |
| delete linked manual | COVERED | `transfers/delete_linked_manual` в `TestPostgres/sql_invariants` |
| delete used owner | COVERED | `transfers/delete_used_owner` в `TestPostgres/sql_invariants` |
| delete used account | COVERED | `transfers/delete_used_account` в `TestPostgres/sql_invariants` |
| delete used batch | COVERED | `transfers/delete_used_batch` в `TestPostgres/sql_invariants` |
| second member failure rolls back header and first row | COVERED | `transfers/second_member_failure_rolls_back_header_and_first_row` в `TestPostgres/sql_invariants` |
| transfer cascade preserves two transactions | COVERED | `transfers/transfer_cascade_preserves_two_transactions` в `TestPostgres/sql_invariants` |
| duplicate rejected pair | COVERED | `rejected_pairs/duplicate_rejected_pair` в `TestPostgres/sql_invariants` |
| same operation on both sides | COVERED | `rejected_pairs/same_operation_on_both_sides` в `TestPostgres/sql_invariants` |
| foreign rejected debit | COVERED | `rejected_pairs/foreign_rejected_debit` в `TestPostgres/sql_invariants` |
| foreign rejected credit | COVERED | `rejected_pairs/foreign_rejected_credit` в `TestPostgres/sql_invariants` |
| missing rejected debit | COVERED | `rejected_pairs/missing_rejected_debit` в `TestPostgres/sql_invariants` |
| missing rejected credit | COVERED | `rejected_pairs/missing_rejected_credit` в `TestPostgres/sql_invariants` |
| bank soft deletion preserves rejected pair | COVERED | `rejected_pairs/bank_soft_deletion_preserves_rejected_pair` в `TestPostgres/sql_invariants` |
| manual debit deletion cascades precisely | COVERED | `rejected_pairs/manual_debit_deletion_cascades_precisely` в `TestPostgres/sql_invariants` |
| manual credit deletion cascades | COVERED | `rejected_pairs/manual_credit_deletion_cascades` в `TestPostgres/sql_invariants` |
| budget boundaries accepted | COVERED | `budgets_and_seed/budget_boundaries_accepted` в `TestPostgres/sql_invariants` |
| duplicate monthly budget | COVERED | `budgets_and_seed/duplicate_monthly_budget` в `TestPostgres/sql_invariants` |
| foreign budget category | COVERED | `budgets_and_seed/foreign_budget_category` в `TestPostgres/sql_invariants` |
| missing budget category | COVERED | `budgets_and_seed/missing_budget_category` в `TestPostgres/sql_invariants` |
| budget mid-month | COVERED | `budgets_and_seed/budget_mid-month` в `TestPostgres/sql_invariants` |
| budget month out of range | COVERED | `budgets_and_seed/budget_month_out_of_range` в `TestPostgres/sql_invariants` |
| budget negative | COVERED | `budgets_and_seed/budget_negative` в `TestPostgres/sql_invariants` |
| budget too large | COVERED | `budgets_and_seed/budget_too_large` в `TestPostgres/sql_invariants` |
| budget NULL category | COVERED | `budgets_and_seed/budget_NULL_category` в `TestPostgres/sql_invariants` |
| delete used category | COVERED | `budgets_and_seed/delete_used_category` в `TestPostgres/sql_invariants` |
| seed marker demo_v1 | COVERED | `budgets_and_seed/seed_marker_demo_v1` в `TestPostgres/sql_invariants` |
| seed unknown key | COVERED | `budgets_and_seed/seed_unknown_key` в `TestPostgres/sql_invariants` |
| seed duplicate | COVERED | `budgets_and_seed/seed_duplicate` в `TestPostgres/sql_invariants` |
| seed NULL key | COVERED | `budgets_and_seed/seed_NULL_key` в `TestPostgres/sql_invariants` |
| single persisted seed marker | COVERED | `budgets_and_seed/single_persisted_seed_marker` в `TestPostgres/sql_invariants` |
| exact stored date and amount edges | COVERED | `historical_calendar_and_money/exact_stored_date_and_amount_edges` в `TestPostgres/sql_invariants` |
| December exclusive cutoff | COVERED | `historical_calendar_and_money/December_exclusive_cutoff` в `TestPostgres/sql_invariants` |
| invalid calendar 10000-01-01 | COVERED | `historical_calendar_and_money/invalid_calendar_10000-01-01` в `TestPostgres/sql_invariants` |
| invalid calendar infinity | COVERED | `historical_calendar_and_money/invalid_calendar_infinity` в `TestPostgres/sql_invariants` |
| invalid calendar -infinity | COVERED | `historical_calendar_and_money/invalid_calendar_-infinity` в `TestPostgres/sql_invariants` |
| invalid calendar 0000-01-01 | COVERED | `historical_calendar_and_money/invalid_calendar_0000-01-01` в `TestPostgres/sql_invariants` |
| invalid calendar 1900-02-29 | COVERED | `historical_calendar_and_money/invalid_calendar_1900-02-29` в `TestPostgres/sql_invariants` |
| invalid calendar 2026-02-30 | COVERED | `historical_calendar_and_money/invalid_calendar_2026-02-30` в `TestPostgres/sql_invariants` |
| invalid amount 0 | COVERED | `historical_calendar_and_money/invalid_amount_0` в `TestPostgres/sql_invariants` |
| invalid amount 100000000000001 | COVERED | `historical_calendar_and_money/invalid_amount_100000000000001` в `TestPostgres/sql_invariants` |
| invalid amount -100000000000001 | COVERED | `historical_calendar_and_money/invalid_amount_-100000000000001` в `TestPostgres/sql_invariants` |
| invalid amount 9223372036854775807 | COVERED | `historical_calendar_and_money/invalid_amount_9223372036854775807` в `TestPostgres/sql_invariants` |
| invalid amount -9223372036854775808 | COVERED | `historical_calendar_and_money/invalid_amount_-9223372036854775808` в `TestPostgres/sql_invariants` |
| opening balance minimum BIGINT | COVERED | `historical_calendar_and_money/opening_balance_minimum_BIGINT` в `TestPostgres/sql_invariants` |
| opening balance maximum BIGINT | COVERED | `historical_calendar_and_money/opening_balance_maximum_BIGINT` в `TestPostgres/sql_invariants` |
| numeric aggregate outside int64 | COVERED | `historical_calendar_and_money/numeric_aggregate_outside_int64` в `TestPostgres/sql_invariants` |
| concurrent identity | COVERED | `TestPostgres/bank_concurrency/commit_first`. Ветка `rollback_first` добавляет альтернативный исход |

## Первичные отказы и исправления

Каталог доказательств текущего прогона — `/private/tmp/task0083.g8qySOYB`. Первый запуск без выделенного Go build cache в sandbox остановился по запрету записи в пользовательский кеш (`no-config.log`). Проверки повторены с изолированным GOCACHE. На первом Docker-прогоне компиляция выявила несовместимость variadic `QueryRow` с сигнатурой readiness. На втором прогоне M02 выявил отсутствующий alias в запросе истории (SQLSTATE 42703), а проверка Goose ожидала отсутствия служебной таблицы после двух попыток захвата lock. В Goose 3.26.0 `HasPending` создаёт историю до захвата session lock. Теперь после ожидания тест требует состояние версии 0 без применения v1 и без прикладных объектов. Первичный вывод и коды сохранены в `first.log`, `first.exit`, `no-config-isolated.log`, `second.log`, `second.exit`. В обоих Docker-прогонах очистка завершилась успешно.

Обычный повторный запуск — `GOCACHE=<изолированный каталог> make test-postgres`. Сценарии безопасности воспроизводит `experiments.py` с временными обёртками из того же каталога. Обёртки меняют только стенд текущего прогона. Для AMD64 используется закреплённый вариант существующего образа и копия Compose с явной платформой. Сценарии SIGINT/SIGTERM относятся к раннеру. Linux-проверки исполняют кросс-собранный Go test binary внутри верифицированного контейнера, используя его loopback-порт. Продуктовый db-init и исходный SQL при этом не меняются.

В проверке сигналов первоначальный выход имел ожидаемые коды 143/130, но сообщение очистки попадало в перенаправленный временный Go JSON. Исправлен вывод через сохранённый stdout. В промежуточном варианте групповой сигнал watchdog из command substitution на Bash 3.2 давал ложные сообщения о таймауте уже завершившихся команд. Подтверждение сигнала самому watchdog и подавление вывода завершённых таймеров устранили ложные сообщения. Сохранены `sigterm-first.log`, `sigint-first.log`, `watchdog-first.log` и финальные `signals-verified.log`, `acceptance-macos.log`. Бюджеты не увеличивались. Первый изолированный AMD64-прогон выявил различие между ID образа и platform manifest digest. Проверка теперь требует точный image reference и совпадение ID либо digest фактического manifest, а также проверяет tmpfs внутри контейнера. `linux-amd64-first.log`, `linux-amd64-first.exit`, `linux-amd64.log`.

## Оценка OBS-058–063 и результаты

- **OBS-058.** Штатный Go JSON, код возврата, `-count=1`, обязательные имена групп и миграционных/конкурентных сценариев, отказ при SKIP. Принудительный запуск только миграционной группы прошёл в Go и завершился кодом 1 на уровне раннера. Принудительный отказ M01 в отдельной копии вернул 1 с подтверждённой очисткой.
- **OBS-059.** Случайные credentials, маркер и явная цепочка принадлежности от Docker labels и ID до версии и роли PostgreSQL. Неверный маркер и недоступная БД привели к коду 1. В обоих случаях SQL-снимки до и после показали четыре базы экземпляра и ноль таблиц public в управляющей БД. Посторонние PG*, DATABASE_URL и Compose-настройки в чистом прогоне не повлияли на результат. Отказ проверки метки при очистке привёл к коду 1. Реальные ресурсы этого эксперимента очищены отдельно после сверки их истинных меток.
- **OBS-060.** Январь 0001 и декабрь 9999 проверяют точные ID, включение и исключение по границам, расходы −30000/30000 и разность 20000 при лимите 50000. Отдельно сохранён исторический декабрь с суммой −100000000010000.
- **OBS-061.** Сопоставлены 122 последовательные метки и одна конкурентная. Из итогового Go-лога получено 210 именованных успешных запусков, включая родительские тесты.
- **OBS-062.** Прогоны уложились в заданные пределы. Финальный macOS-прогон — 14,65 с вместе с Docker, Go-пакет — 10,211 с. Повтор из чистой копии — 14,50 с вместе с Docker, Go-пакет — 7,861 с. Первый прогон из чистой копии с холодным build cache — 36,34 с вместе с Docker, Go-пакет — 7,687 с. Подготовка модулей отделена от команды тестирования.
- **OBS-063.** Внутри BIGINT нарушенные диапазоны приложения возвращают 23514, явное преобразование за обеими границами BIGINT — 22003. Результат SUM(bigint) проверен как NUMERIC с точным значением 10000000000000000000 и противоположным знаком. NOT NULL, UNIQUE и FK проверяются по 23502, 23505 и 23503 отдельно.

| Критерий | Статус | Факт и первичное доказательство |
|---|---|---|
| P01 | PASS | `make test-postgres` на Darwin ARM64, Bash 3.2.57 и Make 3.81, exit 0. PostgreSQL 17.12, пять обязательных групп, очистка. `acceptance-macos.log` |
| P02 | PASS | Повтор из отдельной копии и холодный build cache. Разные проекты, container/network ID, порты и уникальные маркеры. Exit 0. `acceptance-clean.log`, `clean-final.log`, `clean.log` |
| P03 | PASS | M01–M05. До Up холодный каталог пуст. После ошибки 22012 и после Down промежуточные счётчики прикладных таблиц, функций, триггеров, индексов, ограничений и применённой v1 равны нулю. M04 и M05 восстановили версию 1 и структуру; M02 сохранил строки и историю. `acceptance-macos.log` |
| P04 | PASS | Поведение всех 11 таблиц, точные SQLSTATE и ограничения, 123 исторические метки, календарные границы и NUMERIC. `acceptance-macos.log` и таблица сопоставления |
| P05 | PASS | Без конфигурации, неверный маркер, недоступная БД, пропуск группы, принудительный отказ M01 — exit 1. `missing-config-final.log`, `wrong_marker.log`, `unavailable.log`, `skip_group.log`, `forced-test-failure.log` |
| P06 | PASS | Зафиксирован блокер B. Commit A сохранил ID 41, B получил 23505 по банковскому индексу. Rollback A сохранил ID 42 через commit B. Оба мигратора дождались lock и завершились успешно, только один применил v1. Остаточных блокировок нет. `acceptance-macos.log` |
| P07 | PASS | Наблюдалось ожидание DDL. До снятия блокирующей транзакции отсутствовали миграционная сессия, advisory lock, частичные объекты и применённая v1. Следующий Up успешен. `acceptance-macos.log` |
| P08 | PASS | Partial create exit 97, несовпадение метки exit 1, SIGTERM exit 143, SIGINT exit 130. Успешные и прерванные проекты очищены; Docker-снимки до и после идентичны по контейнерам/ID/состоянию, томам, сетям и image tag → ID. `cleanup-final.log`, `signals-verified.log`, `docker-before`, `docker-after` |
| P09 | PASS | Ровно 10 файлов. Git index пуст, HEAD и локальный origin/main исходные. Совпали 471 SHA-256 защищённых файлов и доступных объектов Git. `git diff --check` и пробелы новых файлов проверены. `scope.log` |
| P10 | PASS | Без запущенного тестового PostgreSQL обычный Go suite, tagged gofmt/vet/golangci-lint и make verify завершились 0. Существующие предупреждения сборки MUI о `use client` видны, сборка успешна. Фактический hook ожидает разрешённого коммита. `quality-final.log`, `no-postgres-verify.log` |
| P11 | PASS | Darwin ARM64 и Linux ARM64 нативно, Linux AMD64 в эмуляции. Linux Go suite 210 именованных запусков на обеих архитектурах. Нативный Linux AMD64 отдельно NOT VERIFIED. `acceptance-linux-arm64.log`, `linux-arm64.log`, `acceptance-linux-amd64.log`, `linux-amd64.log` |
| P12 | PENDING | verify-task применён разработчиком. Независимое ревью ожидается в отдельной сессии |
| P13 | PENDING | Удалённый CI ожидает публикации. Три job сохранены или настроены по локально проверенной конфигурации |

## Verify-task

Сверены подтверждённая база, scope DEC-026–031 и затронутые NFR/AC, версия спецификации, release SQL, манифесты, отсутствие staged diff и посторонних изменений, сохранность пользовательского Docker-окружения, обязательные поля журнала и соответствие фактических результатов доказательствам. Проверены SQL-инварианты, ошибки без изменения состояния, миграционные промежуточные состояния и точность денег. Итоговый вердикт **NOT VERIFIED** до независимого ревью и удалённого CI. Журнал готов к передаче reviewer. Независимое ревью **PENDING**, публикация **PENDING**, SHA TASK-008.3 ожидает утверждённого коммита. Изменений AI Harness нет.

## PROMPT-060 и PROMPT-061 — исправления после независимого ревью

PROMPT-060 завершён с вердиктом **CHANGES REQUIRED**, принят руководителем в PROMPT-061. Reviewer подтвердил 210 именованных PASS, все 123 исторические проверки, покрытие 11 таблиц, M01–M05, конкурентные SQL-сценарии, отмену DDL, проверку принадлежности БД, локальные quality gates и совокупный scope из 10 файлов. Независимые статусы P05, P08 и P12 — **FAIL**. Матрица разработчика выше сохранена как исторический результат. Разрешены только правки раннера и этого журнала.

До испытаний исправлений зафиксированы следующие критерии. TERM → KILL — 2 с. Первичная реакция на INT/TERM — до 1 с в контрольном сценарии на простаивающем локальном стенде. Управляемая группа завершается за 4 с от сигнала или дедлайна, включая grace period. Внешний предел для синтетической проверки команды — 8 с, для прерывания реального запуска и очистки — 60 с после получения сигнала. Нормальная очистка одного контейнера и одной сети имеет окно 40 с, включая до 5 с на каждый из двух list и двух inspect, до 10 с на каждое удаление. При timeout операции дополнительно действует grace period. Для полного прогона внешний контроль — 10 минут. Бюджеты Docker, readiness, SQL, Go и CI из PROMPT-059 сохранены.

### Замечания и исправления

| Замечание | Первичный контрпример | Изменение и статус разработчика |
|---|---|---|
| R-008.3-01 / ERR-023, HIGH | Дедлайн 1 с, функция в лидере группы обработала TERM и вышла с 0. Исходный bounded вернул 0. `before-023-shared-leader.log` | Завершение команды и watchdog атомарно конкурируют за каталог в приватном временном каталоге. При победе watchdog отмечает дедлайн и раннер возвращает 124. Раннер дожидается watchdog, который посылает группе TERM и после 2 с KILL при наличии группы, даже если лидер уже завершился. Исправление проверено F01–F03 |
| R-008.3-02 / ERR-024, MEDIUM | Процесс тестов вернул 42, jq вернул 5 при повреждённом JSON и подменил итоговый статус. `before-024.log` | Коды Go и JSON сохраняются отдельно. Основной приоритет у Go, затем JSON и проверки обязательных результатов, затем cleanup. Отказ cleanup диагностируется при сохранении более раннего кода. Исправление проверено F04 и F08 |
| R-008.3-03 / ERR-025, MEDIUM | При адресном SIGTERM родителю на пути `$(bounded …)` выход 143 произошёл спустя 2,062 с после сигнала при дочернем sleep 2. `before-025.log` | Захват stdout выполняется через приватный файл, а PID команды и watchdog остаются у родительского раннера. Сигнал во время запуска запоминается до регистрации PID. Во время cleanup повторные сигналы регистрируются, очистка продолжается со своими бюджетами. Исправление проверено F05–F08 |

Исторические ERR-017–022 имеют Severity MEDIUM. ERR-017 — сигнатура QueryRow в readiness, ERR-018 — отсутствующий alias в запросе истории, ERR-019 — неверное ожидание о времени создания истории Goose, ERR-020 — потерянное сообщение cleanup при перенаправлении stdout, ERR-021 — ложная диагностика дедлайна watchdog, ERR-022 — проверка ID образа и platform manifest digest на AMD64. Эти исправления относятся к предыдущей реализации. По OBS-068 точное первоначальное сообщение компилятора ERR-017 и первоначально сравнивавшиеся значения ERR-022 **NOT VERIFIED**. Позднейшее воспроизведение и успешные прогоны подтверждают отдельные наблюдения.

По OBS-069 две внутренние Git ref Codex уже отсутствовали при новом preflight относительно исторического снимка. Причина неизвестна, их историческая сохранность **NOT VERIFIED**. Доступные Git-объекты из нового preflight сохранились. По OBS-070 отдельная матрица verify-task ниже. AI Harness сохранён.

### Независимая матрица PROMPT-060

| Критерии | Результат по данным руководителя |
|---|---|
| P01–P04, P06–P07 | Подтверждены 210 именованных PASS, сопоставление 123 проверок, все 11 таблиц, M01–M05, конкурентность и отмена DDL |
| P05 | **FAIL**, ERR-023–024 |
| P08 | **FAIL**, ERR-025 |
| P09–P10 | Подтверждены scope из 10 файлов и существующие локальные quality gates |
| P11 | Первичные платформенные результаты выше. Нативный Linux AMD64 **NOT VERIFIED** |
| P12 | **FAIL**, OBS-070 и незакрытые замечания |
| P13 | **PENDING**, публикации нет |

### Адресная матрица PROMPT-061

Доказательства находятся в `/private/tmp/task0083-review.ImkEGGNQ`. `before.py`, сохранённая копия исходного раннера и `before-023-shared-leader.sh` воспроизводят первоначальные результаты. `make-probes.py` извлекает актуальные механизмы в изолированные скрипты, `mechanisms.sh` содержит дополнительные сигнальные пробы. `experiments.py` использует временные обёртки и создаёт одноразовые проекты. Эксперименты с отказом удаления удаляли остатки адресно после проверки действительных меток. Имитаторы вывода и ошибок находятся вне репозитория.

| ID | Статус | Команда, результат и доказательство |
|---|---|---|
| F01 | PASS | `/bin/bash mechanisms.sh 01`, коды 0 и 37, 0,36 с с дополнительной проверкой позднего выхода потомка, watchdog присоединён, сообщений о дедлайне нет. `F01-accepted.log` |
| F02 | PASS | `mechanisms.sh 02`, обработчик TERM вернул 0, bounded вернул 124, 3,04 с от запуска. `F02-accepted.log` |
| F03 | PASS | `mechanisms.sh 03`, лидер вышел по TERM, игнорирующий TERM потомок остановлен после grace, bounded вернул 124, посторонний контрольный процесс жив, 3,03 с от запуска. На Linux потомок виден как zombie, работающего процесса нет. `F03-accepted.log`, `linux-arm-shell-accepted.log`, `linux-amd-shell-accepted.log` |
| F04 | PASS | `experiments.py`, выходы по пяти комбинациям 42, 5, 42, 1, 0. При первой комбинации есть обе диагностики. `F04-*.log` |
| F05 | PASS | `experiments.py capture-term`, прервана Compose-команда с stdout-захватом на частичном старте. Выход 143, реакция 0,001 с, потомок завершён за 2,026 с, выход с очисткой за 2,502 с. Разовая диагностика Bash `child setpgid` наблюдалась в первом принятом сигнальном прогоне и сохранена в `capture-term-first.log`. В нём также подтверждены завершение группы и очистка. `capture-term.log` |
| F06 | PASS | `experiments.py capture-int`, выход 130, реакция 0,001 с, потомок завершён за 2,021 с, очистка и выход за 2,554 с. `capture-int.log` |
| F07 | PASS | `experiments.py go-term go-int`, выходы 143 и 130. Реакция 0,001 с в обоих случаях, потомки завершены за 2,014 и 2,013 с, выход с очисткой за 2,652 и 2,709 с. `go-term.log`, `go-int.log` |
| F08 | PASS | `experiments.py cleanup-*`, таймаут удаления с порогом 10 с дал итог 1, весь эксперимент 14,886 с. Отказ cleanup после успеха дал 1, после первичного отказа — 42, при ложной метке — 1. TERM и повторный INT во время очистки позволили завершить удаление, итог 143 за 1,399 с от сигнала. `cleanup-*.log` |
| F09 | PASS | `make test-postgres` и та же команда из чистой копии завершились 0. Оба финальных прогона по 210 именованных PASS, все обязательные группы, M01–M05, конкуренция и отмена, без ложных сообщений watchdog. Полное время 11,61 и 11,17 с, Go-пакет 7,779 и 7,637 с. Первый прогон из чистой копии с холодным build cache занял 18,01 с. `macos-accepted.log`, `clean-accepted.log`, `clean.log` |
| F10 | NOT VERIFIED полностью | Штатный macOS ARM64-прогон и адресные shell-пробы на Linux ARM64 и Linux AMD64 в эмуляции. Полный Linux ARM64-прогон не выполнен. Автопроверка разрешений заблокировала подключение сокета Docker VM к контейнеру из-за расширенного доступа к daemon. Пробная установка инструментов без сокета завершилась по таймауту. Нативный AMD64 не проверялся. `linux-arm-shell-accepted.log`, `linux-amd-shell-accepted.log`, `linux-tooling.log` |
| F11 | PASS | `bash -n scripts/test-postgres.sh`, `git diff --check`, `make verify` без тестового PostgreSQL. Отдельный shellcheck недоступен. `verify-final.log` |
| F12 | PASS в области проверок разработчика | Изменены два разрешённых файла. Восемь других файлов реализации и остальные доступные защищённые объекты сохранились. Совокупный scope 10 файлов, HEAD и origin/main совпадают с исходными, index пуст, REPORT.md сохранён. Итоговый вердикт verify-task отражён отдельно. `scope.log`, `docker-before`, `docker-after` |

Дополнительная проба показала, что лидер может штатно завершиться раньше потомка. Раннер теперь дожидается всей группы и на этом пути. На Linux с PID 1 без сборки дочерних процессов первая проба ошибочно увидела уже завершившийся процесс как активный. Первичный вывод сохранён в `linux-group-check.log`. Финальная версия сверяет состояния группы в `/proc`, исключает zombie и сохраняет код 0 после штатного выхода последнего работающего процесса. Финальные F01 на обеих Linux-платформах подтверждают это при неизменных бюджетах.

P05 после исправления — **PASS разработчика**. Помимо F02/F04 повторены неверный маркер, недоступная БД и пропуск группы, коды 1 во всех случаях, `p05.log`. P08 после исправления — **PASS разработчика** по F05–F08 и снимкам Docker. Независимая повторная приёмка ERR-023–025, P05 и P08 — **PENDING**. Публикация и CI — **PENDING**.

### Отдельная матрица verify-task

| Шаг skill | Метод, применимость и доказательства | Результат |
|---|---|---|
| 1. Контекст | Сверены PROMPT-061, предоставленные им итоги PROMPT-060, применимые AGENTS, DEC-026–031, NFR-TEST-001, NFR-AGENT-001, AC-PROCESS-001, AC-AGENT-001 и критерии SQL/миграций из TASK-008.3. Исходные HEAD, ветка, origin/main и пользовательская правка зафиксированы до изменений | PASS по доступным данным |
| 2. Git и scope | `git status --short --untracked-files=all`, `git rev-parse HEAD origin/main`, `git diff --check` для базового диапазона, index и рабочего дерева, отдельная проверка новых текстов. SHA-256 по `before.sha`, восемь файлов реализации и REPORT.md сохранены. Спецификация совпадает с утверждённым SHA, SQL v1 и модули неизменны | PASS для текущей базы. Исторические Codex refs NOT VERIFIED |
| 3. Требования и регрессии | F01–F10, регрессии времени, exit status, сигналов, проверки принадлежности ресурсов по меткам. Повторный Go JSON подтвердил все 210 имён, миграции, SQL, конкуренцию и отмену. Внешние HTTP/Origin/CSRF, версии схемы и UI изменения не затронули | PASS для локальных прогонов, полный штатный Linux ARM64 NOT VERIFIED |
| 4. Выполнение и доказательства | Исходные и итоговые наблюдения в `before-0*.log`, F01–F12 и `verify-final.log`. Сверены лимиты до запуска, состояние до исправления, коды и измерения. Чистая копия выполнила штатный сценарий, пользовательские Docker-контейнеры, сети, volumes и tag→ID сверены. OpenAPI и Playwright отдельно не менялись и не перезапускались | PASS для выполненных проверок, CI и полный Linux ARM64 NOT VERIFIED |
| 5. Журнал | Сверены TASK-ID, дата, инструмент, доступные оригиналы постановок, ссылка на результаты reviewer из PROMPT-061, область, требования, результаты, ошибки, временные доказательства, ограничения. Точный вариант модели, полное время задачи и стоимость неизвестны. SHA ожидает согласования | PASS |
| 6. Отчёт и вердикт | Исторические FAIL и CHANGES REQUIRED сохранены. Результаты разработчика отделены от повторного независимого ревью и публикации. Подтверждена проверяемость исправлений по первичным логам | **NOT VERIFIED** до полного Linux ARM64-прогона и внешних проверок |

Повторное независимое ревью **PENDING**. Публикация **PENDING**. Коммит, push и изменение индекса не выполнялись.

## PROMPT-062 и PROMPT-063 — timeout, сигнал и очистка

По итогам PROMPT-062, предоставленным в PROMPT-063, второй независимый вердикт — **CHANGES REQUIRED**. ERR-023 и ERR-025 — PARTIALLY RESOLVED. ERR-024 — RESOLVED, CLOSED. ERR-026 (HIGH) — OPEN. OBS-070 — CLOSED. DEC-032 — APPROVED, OBS-071 — ACCEPTED. Утверждённые границы платформенной проверки сохранены. Изменения разрешены только в раннере и журнале.

До испытаний зафиксированы прежние бюджеты. Grace period TERM → KILL — 2 с, реакция — до 1 с, завершение группы — до 4 с, полный эксперимент от сигнала до выхода с очисткой — до 60 с. Для Docker-проб сигнал отправляется после сообщения watchdog и подтверждения живого потомка. Используется штатный лимит 5 с команды Compose ps. Синтетические пробы используют дедлайн 1 с. Операционные лимиты PROMPT-061 без изменений.

### Матрица независимой приёмки PROMPT-062

| Критерий | Результат |
|---|---|
| P01 | Ранее принятый PASS сохранён |
| P02 | Ранее принятый PASS сохранён |
| P03 | Ранее принятый PASS сохранён |
| P04 | Ранее принятый PASS сохранён |
| P05 | **PASS** по PROMPT-062 |
| P06 | Ранее принятый PASS сохранён |
| P07 | Ранее принятый PASS сохранён |
| P08 | **FAIL**, ERR-026 |
| P09 | Ранее принятый PASS сохранён |
| P10 | Ранее принятый PASS сохранён |
| P11 | Ранее принятые адресные платформенные результаты сохранены с DEC-032. Нативный Linux AMD64 NOT VERIFIED |
| P12 | **FAIL**, до устранения оставшихся замечаний. OBS-070 закрыто |
| P13 | **PENDING**, публикации нет |

### ERR-026 и исправление PROMPT-063

Первичный повтор на Bash 3.2 дал `primary=143 cleanup_capture_status=124 ids=<>` после дедлайна 1 с и SIGTERM в grace period. Команда очистки выводила `simulated-container` и возвращала 0. Этот пример использовал только процессы и временный каталог. Docker и SQL в нём не запускались.

В исходном раннере `interrupted` обходил штатное удаление общих отметок `operation-finished` и `deadline`. Каждый вызов `bounded` теперь получает отдельный подкаталог с монотонным номером. Watchdog и родитель используют только отметки этого вызова. При прерывании раннер завершает watchdog, дожидается управляемой группы, затем запускает cleanup. Оставшиеся отметки прерванного вызова удаляются вместе с приватным корневым каталогом. Следующие команды не читают эти отметки. Ожидание учитывает повторный сигнал. Очистка восстанавливает stderr раннера, поскольку сигнал может прийти во время ожидания watchdog с подавленным stderr.

Промежуточный Docker-прогон подтвердил удаление ресурсов по SIGINT и SIGTERM, но проверка не увидела сообщения получения ID из-за унаследованного stderr. Логи `grace-*-first.log` сохранены. После восстановления stderr конечный эксперимент подтвердил и результат, и диагностику. В защитной пробе контейнер с подменённой меткой не удалялся раннером, а уже пустая сеть удалялась. Первоначальный проверочный скрипт ошибочно ожидал сохранённую сеть. Защитная проба повторена с проверкой фактического отсутствия сети. `grace-mismatch-harness-first.log`, `mismatch-final.log`.

Доказательства PROMPT-063 находятся в `/private/tmp/task0083-063.jy8iZ2V4`. Синтетические проверки воспроизводятся через `synthetic.py before|after`, адресные Docker-инъекции через временные `experiments.py` и `wrapper.py`. В репозиторий механизмы экспериментов не добавлены. При воспроизведении следует создавать новые приватные файлы и очищать только ресурсы с подтверждёнными метками эксперимента.

### Адресная матрица G01–G08

| ID | Статус | Команда и результат |
|---|---|---|
| G01 | PASS | `python3 synthetic.py before` воспроизвёл ERR-026. Bash 3.2, дедлайн 1 с, `primary=143 cleanup_capture_status=124 ids=<>`. Сигнал → выход 3,038 с. `before-G01.log` |
| G02 | PASS | `experiments.py grace-term`. SIGTERM после фиксации 5-секундного дедлайна и пока потомок работал, примерно через 0,012 с после TERM watchdog. Проба подтвердила завершение группы до перечисления, точный ID, удаление контейнера и сети, выход 143 за 2,562 с. `grace-term.log` |
| G03 | PASS | `experiments.py grace-int`. SIGINT в той же фазе, примерно через 0,011 с после TERM watchdog. Точный ID, удаление контейнера и сети, выход 130 за 2,520 с. `grace-int.log` |
| G04 | PASS | `synthetic.py after`. После 124 вторая операция вернула собственные 0, 37, 124. После прерванного grace очистка вернула 0 с `simulated-container`, 37 или собственный 124, наружный статус всегда 143. В случае второго таймаута видны обе диагностики. `after-G04-*.log` |
| G05 | PASS | `experiments.py grace-repeat grace-mismatch`. Повторный INT во время очистки сохранил первичный 143, удаление завершилось за 2,821 с и контрольный посторонний процесс выжил. Подменённая метка запретила удаление контейнера, сохранила 143 и дала диагностику. Контейнер затем удалён адресно после проверки действительных меток. `grace-repeat.log`, `grace-mismatch.log`, `mismatch-final.log` |
| G06 | PASS | F01–F03 повторены на Bash 3.2 и доступном Linux Bash 5.3.9 в существующем Docker VM. Коды F04: 42, 5, 42, 1, 0. Повторены F05–F08, включая timeout удаления 10 с, отказ cleanup с сохранением 42, 130/143 и повторный сигнал. Нового Linux-стенда и подключения сокета к контейнеру не потребовалось. `F0*.log`, `capture-*.log`, `regressions-final.log`, `linux-bash.log` |
| G07 | PASS | Два штатных `make test-postgres` на macOS ARM64, второй из независимой копии. По 210 уникальных именованных PASS, M01–M05, обязательные группы, SQL, конкуренция, отмена и восстановление, очистка без ложных дедлайнов. Полное время 10,89 и 10,59 с. `bash -n`, `git diff --check` и `make verify` без тестового PostgreSQL прошли. `macos-final.log`, `clean-final.log`, `verify.log` |
| G08 | PASS разработчика | 507 контрольных сумм текущего preflight совпали. Изменены два разрешённых файла, совокупный scope 10 файлов, HEAD и origin/main исходные, Git index пуст, REPORT.md сохранён. Docker-снимки до и после совпали. `scope.log`, `docker-before`, `docker-after` |

P05 **PASS** по PROMPT-062, регрессии F02/F04 подтверждены. P08 **PASS разработчика** после PROMPT-063. Повторная независимая оценка P08 и P12 — **PENDING**. ERR-023, ERR-025 и ERR-026 исправлены и перепроверены разработчиком, независимая повторная приёмка **PENDING**. ERR-024 остаётся **CLOSED**.

### Verify-task для PROMPT-063

| Шаг skill | Метод и доказательство | Результат |
|---|---|---|
| 1. Контекст | Сверены постановки PROMPT-062/063 в доступном изложении, AGENTS, DEC-026–032, требования NFR-TEST-001, NFR-AGENT-001 и критерии AC-PROCESS-001, AC-AGENT-001. Установлены подтверждённая база и изначальное пользовательское изменение | PASS |
| 2. Git и scope | `git status`, `git rev-parse HEAD origin/main`, `git diff --check` в базовом диапазоне, index и рабочем дереве, проверка пробелов новых файлов и SHA-256. Утверждённая спецификация и SQL v1 сохранены. `scope.log` | PASS для текущего preflight. Историческая сохранность двух refs NOT VERIFIED |
| 3. Требования и регрессии | G01–G07, непосредственное подтверждение перечисления и удаления, коды и измерения, повторение M01–M05 и всех 210 имён, unchanged Go suite. Продуктовые, HTTP и UI проверки отдельно не требовались | PASS |
| 4. Выполнение и доказательства | Сохранены первичный отказ, результаты промежуточного восстановления stderr, окончательные коды и измерения. Чистый прогон и сравнение Docker-снимков подтверждены. Linux Bash проверен по DEC-032, отдельный полный Linux-прогон в этой итерации не заявляется | PASS по согласованному объёму |
| 5. Журнал | Сверены обязательные поля, источники, исторические отрицательные результаты, замечания, результаты и ограничения. Точный вариант модели, фактическое полное время задачи и стоимость неизвестны. SHA ожидает согласования | PASS |
| 6. Отчёт и вердикт | Проверки разработчика G01–G08 подтверждены. Исторические вердикты сохранены, результат разработчика отделён от независимого | **PASS в области PROMPT-063 по DEC-032** |

Независимое повторное ревью и публикация — **PENDING**. Удалённый CI не проверялся. Коммит, push и изменение индекса не выполнялись.

## PROMPT-064 и PROMPT-065 — локальная приёмка завершена

**TASK-008.3 — LOCAL ACCEPTANCE COMPLETE / READY FOR PUBLICATION.**

По результатам третьего независимого ревью, предоставленным руководителем в PROMPT-065, вердикт PROMPT-064 — **APPROVED**, обязательных замечаний нет. Руководитель принял результаты и завершил локальную техническую приёмку. ERR-023, ERR-024, ERR-025 и ERR-026 — **RESOLVED, CLOSED**. G01–G08 — **PASS**, verify-task — **PASS в области DEC-032**. Подтверждены 210 уникальных именованных PASS в каждом из двух финальных прогонов, сохранность покрытия 123 исторических проверок, соблюдение DEC-026–032 и совокупный scope из 10 файлов. Вердикты PROMPT-060 и PROMPT-062 **CHANGES REQUIRED** и первоначальные FAIL по P05, P08 и P12 сохранены выше.

Reviewer самостоятельно проверил на Bash 3.2 оба сигнала после фиксации дедлайна. После SIGTERM и SIGINT получены `cleanup_capture_status=0` и `simulated-container`. Итоговые коды — 143 и 130 соответственно, выход в обоих случаях приблизительно через 2,03 с после сигнала. Результаты Docker, PostgreSQL и `make verify` reviewer подтвердил по первичным логам разработчика. [Первичные доказательства разработчика](/private/tmp/task0083-063.jy8iZ2V4).

**OBS-072 — CLOSED.** В первом совместном Docker-сценарии ресурсы были удалены, но диагностика получения ID не отобразилась. EXIT cleanup мог наследовать перенаправление stderr из ожидания watchdog. В рамках ERR-025/026 исходный stderr сохранён на FD 4 и восстанавливается при входе в cleanup. Повторные SIGTERM и SIGINT подтвердили получение ID, доступность диагностики и удаление ресурсов. Отдельный ERR-027 не назначался. Расхождение с ожиданием экспериментального стенда о сохранении пустой сети относилось к проверочному сценарию. [Первый прогон SIGTERM](/private/tmp/task0083-063.jy8iZ2V4/grace-term-first.log), [повтор SIGTERM](/private/tmp/task0083-063.jy8iZ2V4/grace-term.log), [повтор SIGINT](/private/tmp/task0083-063.jy8iZ2V4/grace-int.log), [перепроверка пустой сети](/private/tmp/task0083-063.jy8iZ2V4/mismatch-final.log).

| Критерий | Итог локальной приёмки |
|---|---|
| P01 | PASS — штатный запуск |
| P02 | PASS — повтор и чистая копия |
| P03 | PASS — M01–M05 |
| P04 | PASS — SQL-инварианты и историческое покрытие |
| P05 | PASS — защита от ложного успеха |
| P06 | PASS — конкурентные сценарии |
| P07 | PASS — отмена и восстановление |
| P08 | PASS — изоляция и очистка, включая сигналы после дедлайна |
| P09 | PASS — сохранность v1 и scope |
| P10 | PASS — согласованные локальные quality gates |
| P11 | PASS в области DEC-032 — платформенные ограничения перечислены ниже |
| P12 | PASS — verify-task в области DEC-032 и независимое ревью APPROVED |
| P13 | PENDING — удалённый CI после публикации |

**NOT VERIFIED.** Полные повторные Linux-прогоны финального раннера, историческая сохранность отсутствующих внутренних Codex refs, точное первоначальное сообщение компилятора ERR-017, первоначально сравнивавшиеся значения ERR-022 и предварительная фиксация всех исторических покомпонентных бюджетов.

**PENDING.** Фактический автоматический pre-commit, публикация, удалённый CI и полный нативный Linux AMD64 через GitHub Actions. TASK-008.3 закрывается после успешного автоматического pre-commit, публикации и подтверждения `verify`, `compose-smoke` и `postgres-integration`. TASK-008 в целом остаётся открытой.

Финализация PROMPT-065 затрагивает только этот журнал. Проверка verify-task для финализации сверяет согласованный scope, историю ревью, ограничения, исходную базу, Git index и контрольные суммы защищённых путей до и после правки. Штатные прогоны PostgreSQL и контролируемые эксперименты не повторялись. [Снимок до правки](/private/tmp/task0083-065.c1hzXdq2/before.sha), [снимок после правки](/private/tmp/task0083-065.c1hzXdq2/after.sha), [проверка scope](/private/tmp/task0083-065.c1hzXdq2/scope.log).
