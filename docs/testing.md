# Проверки API: результаты и запросы

Адрес: `http://localhost:8080`. POST отправлять с `Content-Type: application/json`; у GET тела нет. `<ID1>`, `<ID2>` заменять UUID из ответов. При новом прогоне менять префикс ключей `manual-...`.

В [Swagger UI](http://localhost:8081) эти же запросы выполняются через **Try it out**; порт `8081` проксирует методы API к приложению.

Клиентский ключ в заголовке задаётся без префиксов `client:` и `internal:`. Значение из столбца БД `idempotency_key` не нужно целиком переносить в запрос.

## Результаты ручного прогона 2026-12-08

- **TC-01–TC-13:** пройдены по сообщению проверяющего. Для основных запросов, конфликта ключа и отсутствия новых записей при повторе также предоставлены ответы API и данные БД. Отдельный протокол каждого граничного подварианта не фиксировался.
- **TC-15:** результат не подтверждён; ниже оставлена ручная проверка с недоступным адресом поставщика без отдельного тестового сервера.
- **TC-18:** последовательные повторы проверены; параллельный запуск десяти запросов не подтверждён. Конкурентную часть пока не считаем пройденной.
- **TC-14, TC-16, TC-17, TC-19, TC-20:** не отмечены как пройденные. Они вынесены в план автоматических и расширенных проверок в конце документа.
- **Интеграционные тесты:** не запускались проверяющим. Результат автоматических тестов текущей версии не зафиксирован.

## Запросы для повторной ручной проверки

### TC-01. Создание обновления

1. `POST /update`, заголовок `Idempotency-Key: manual-01`:

```json
{"pair":"EUR/MXN"}
```

2. Сохранить полученный `id` как `ID1`.

Ожидается: `202`, `Location: /by-id?id=<ID1>`. В ответе есть `id`, `pair`, `status`, `created_at`. Статус может сразу оказаться завершённым.

### TC-02. Получение по ID

1. Выполнить после TC-01:

```http
GET /by-id?id=<ID1>
```

2. Повторять GET до `succeeded` или `failed`.

Ожидается при рабочем поставщике: `200`, `succeeded`, строка `price`, поля `provider_date` и `updated_at`. Сохранить ответ для сравнения в TC-07.

### TC-03. Последний успешный курс пары

После успешного TC-02, до других обновлений этой пары:

```http
GET /by-pair?pair=EUR%2FMXN
```

Ожидается: `200`, ID, цена и время совпадают с операцией `ID1`.

### TC-04. Повтор ключа и пары

1. Повторить `POST /update` с ключом из TC-01: `Idempotency-Key: manual-01`.

```json
{"pair":"EUR/MXN"}
```

2. Сравнить ответ с TC-01/TC-02.

Ожидается: `202`, прежние `ID1` и `created_at`. Завершённый результат не изменился.

### TC-05. Один ключ с другой парой

`POST /update`, уже занятый ключ `Idempotency-Key: manual-01`:

```json
{"pair":"USD/MXN"}
```

Ожидается: `409`; операция `ID1` не меняется.

### TC-06. Два запроса без ключа

Дважды отправить `POST /update` без заголовка `Idempotency-Key`:

```json
{"pair":"EUR/MXN"}
```

Ожидается: два ответа `202`, разные ID. Заголовок нужно убрать, а не передать пустым.

### TC-07. Новое обновление и история

1. Сохранить ответ `GET /by-id?id=<ID1>` после успеха TC-02.
2. `POST /update`, новый ключ `Idempotency-Key: manual-02`:

```json
{"pair":"EUR/MXN"}
```

3. Сохранить новый ID как `ID2`. Повторять `GET /by-id?id=<ID2>` до `succeeded`.
4. Выполнить:

```http
GET /by-pair?pair=EUR%2FMXN
```

```http
GET /by-id?id=<ID1>
```

Ожидается: по паре возвращается `ID2`, по `ID1` — прежние цена, дата и время. Числовые значения курса двух операций могут совпасть.

### TC-08. Все шесть пар

Каждый JSON отправить отдельно в `POST /update` без ключа:

```json
{"pair":"EUR/USD"}
```

```json
{"pair":"EUR/MXN"}
```

```json
{"pair":"USD/EUR"}
```

```json
{"pair":"USD/MXN"}
```

```json
{"pair":"MXN/EUR"}
```

```json
{"pair":"MXN/USD"}
```

Ожидается: шесть ответов `202`. При рабочем поставщике все операции завершаются успешно.

### TC-09. Некорректные пары

Каждую строку отправить отдельным `POST /update` без ключа:

| Тело запроса | Ожидается |
|---|---|
| `{"pair":"EUR/EUR"}` | `400` |
| `{"pair":"GBP/MXN"}` | `400` |
| `{"pair":"eur/mxn"}` | `400` |
| `{"pair":"EURMXN"}` | `400` |
| `{"pair":"EUR/MXN/USD"}` | `400` |
| `{"pair":" EUR/MXN "}` | `400` |
| `{"pair":""}` | `400` |
| `{}` | `400` |

Операции не создаются.

### TC-10. Неверный JSON, поле или тип

Каждый пример отправить отдельным `POST /update`. Ожидается `400`.

Неизвестное поле:

```json
{"pair":"EUR/MXN","price":"100"}
```

Неверный тип:

```json
{"pair":123}
```

Повреждённый JSON:

```text
{"pair":"EUR/MXN",}
```

Два JSON-значения в одном теле:

```text
{"pair":"EUR/MXN"} {}
```

Пустое тело:

```bash
curl -i -X POST http://localhost:8080/update \
  -H 'Content-Type: application/json' \
  --data-binary ''
```

Дополнительная проверка лимита: при `MAX_BODY_BYTES=4096` ожидается `413` для следующего запроса:

```bash
printf '{"pair":"EUR/MXN","padding":"%05000d"}' 0 | \
  curl -i -X POST http://localhost:8080/update \
    -H 'Content-Type: application/json' \
    --data-binary @-
```

### TC-11. Ограничения ключа

Во всех запросах `POST /update` тело одинаковое:

```json
{"pair":"EUR/MXN"}
```

| Заголовок | Ожидается |
|---|---|
| `Idempotency-Key: bad key` | `400` |
| `Idempotency-Key: ключ` | `400` при отправке HTTP-клиентом, допускающим эти байты |

Граничная длина ключа — 128 и 129 ASCII-символов:

```bash
key128=$(printf '%0128d' 0)
curl -i -X POST http://localhost:8080/update \
  -H 'Content-Type: application/json' \
  -H "Idempotency-Key: $key128" \
  -d '{"pair":"EUR/MXN"}'

key129=$(printf '%0129d' 0)
curl -i -X POST http://localhost:8080/update \
  -H 'Content-Type: application/json' \
  -H "Idempotency-Key: $key129" \
  -d '{"pair":"EUR/MXN"}'
```

Ожидается: первый запрос — `202`, второй — `400`.

Явно пустой заголовок и два заголовка с одним именем — оба запроса должны дать `400`:

```bash
curl -i -X POST http://localhost:8080/update \
  -H 'Content-Type: application/json' \
  -H 'Idempotency-Key;' \
  -d '{"pair":"EUR/MXN"}'

curl -i -X POST http://localhost:8080/update \
  -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: a' \
  -H 'Idempotency-Key: b' \
  -d '{"pair":"EUR/MXN"}'
```

### TC-12. Неверный и неизвестный ID

| Запрос | Ожидается |
|---|---|
| `GET /by-id?id=abc` | `400` |
| `GET /by-id` | `400` |
| `GET /by-id?id=00000000-0000-4000-8000-000000000001` | `404`, если такого ID нет в БД |

### TC-13. Неверная пара и отсутствие курса

| Запрос | Ожидается |
|---|---|
| `GET /by-pair?pair=EUR%2FEUR` | `400` |
| `GET /by-pair?pair=GBP%2FMXN` | `400` |
| `GET /by-pair` | `400` |
| `GET /by-pair?pair=USD%2FEUR` | `404` только при отсутствии успешной истории этой пары |

Последний вариант выполнять до обновлений выбранной пары, например до TC-08. Уже существующую историю не удалять ради этой проверки.

### TC-15. Ошибка поставщика и повтор failed

Проверка выполняется через curl на `8080`. Условие: для EUR/MXN уже сохранён успешный результат. Использовать тестовое окружение: смена `PROVIDER_URL` пересоздаёт контейнер приложения.

1. Сохранить текущий ответ:

```http
GET /by-pair?pair=EUR%2FMXN
```

2. В терминале указать корректный по формату, но недоступный адрес поставщика. `127.0.0.1:1` здесь относится к самому контейнеру приложения:

```bash
PROVIDER_URL=http://127.0.0.1:1/rates docker compose up -d --no-build quotes
```

3. Создать операцию:

```bash
curl -i -X POST http://localhost:8080/update \
  -H 'Content-Type: application/json' \
  -H 'Idempotency-Key: manual-failed-01' \
  -d '{"pair":"EUR/MXN"}'
```

4. По новому ID дождаться `200`, `status: failed`, непустого `failure`. GET по паре должен возвращать прежний успешный результат:

```http
GET /by-id?id=<НОВЫЙ_ID>
```

```http
GET /by-pair?pair=EUR%2FMXN
```

5. Вернуть прежний адрес поставщика. В примере ниже — стандартный Frankfurter. Затем пересоздать Swagger, чтобы nginx заново разрешил адрес контейнера приложения:

```bash
PROVIDER_URL=https://api.frankfurter.dev/v2/rates docker compose up -d --no-build quotes
docker compose up -d --no-build --no-deps --force-recreate swagger
```

6. Повторить curl из шага 3 с тем же ключом. Ожидается `202`, прежние ID и `created_at`, статус `failed`; новая операция не создаётся.
7. Отправить тот же JSON с новым `Idempotency-Key: manual-failed-02`. Ожидается новый ID и последующий `succeeded` при доступном поставщике.


### TC-18. Конкурентный повтор ключа

Из Bash отправить 10 запросов параллельно:

```bash
results_dir=$(mktemp -d)

for i in {1..10}; do
  curl -sS \
    -o "$results_dir/$i.json" \
    -w '%{http_code}\n' \
    -X POST http://localhost:8080/update \
    -H 'Content-Type: application/json' \
    -H 'Idempotency-Key: manual-concurrent-01' \
    -d '{"pair":"EUR/MXN"}' &
done

wait
cat "$results_dir"/*.json
```

Ожидается: все ответы `202`, один и тот же ID. Статусы могут различаться из-за фоновой обработки.

В БД выполнить:

```sql
SELECT count(*)
FROM quote_operations
WHERE idempotency_key = 'client:manual-concurrent-01';
```

Ожидается `1`.

## План автоматических и расширенных проверок

Эти сценарии не входят в подтверждённый ручной прогон. Наличие связанного теста в исходниках не означает, что он был запущен и прошёл. Для полного ручного повторения нужен управляемый поставщик или отдельная подготовка БД; замедлять рабочий код через `time.Sleep` не требуется.

| Кейс | Что проверять | Связанные тесты в проекте |
|---|---|---|
| TC-14 | Предыдущая успешная цена доступна, пока новое обновление остаётся pending | `TestWorkerHistory` в [service_test.go](../internal/quote/service_test.go) использует управляемый поставщик |
| TC-16 | Последний сохранённый успех выбирается независимо от даты поставщика | `TestHistoryAndSaveOrder` в [store_test.go](../internal/storage/postgres/store_test.go), нужен PostgreSQL |
| TC-17 | Точная цена и отклонение некорректного ответа поставщика | `TestFetch` в [frankfurter_test.go](../internal/provider/frankfurter_test.go), `TestGatewayConventions` в [gateway_test.go](../internal/app/gateway_test.go), `TestHistoryAndSaveOrder` в [store_test.go](../internal/storage/postgres/store_test.go) |
| TC-19 | Отмена обработки оставляет pending, новый воркер подхватывает ту же заявку | `TestStopDuringFetch` и `TestStartupRecoveryAndDatabaseRetry` в [service_test.go](../internal/quote/service_test.go); `TestShutdownDuringActiveWork` в [lifecycle_test.go](../internal/app/lifecycle_test.go) требует PostgreSQL |
| TC-20 | Повтор сохранения результата после ошибки БД без нового обращения к поставщику | `TestStartupRecoveryAndDatabaseRetry` в [service_test.go](../internal/quote/service_test.go) имитирует ошибки записи; интеграционный `TestRecoveryAfterDatabaseTimeout` в [recovery_test.go](../internal/app/recovery_test.go) проверяет тайм-аут чтения, а не остановку БД в момент записи |

Для TC-20 полный сценарий с реальной недоступностью БД именно при сохранении остаётся отдельной неподтверждённой проверкой. Его нельзя считать пройденным только по тесту тайм-аута чтения.

## Что запускают make test и make integration

- `make test` выполняет `go test ./...`: выбирает и unit-, и интеграционные тесты. Но тесты PostgreSQL вызывают `t.Skip`, если не задана `TEST_DATABASE_URL`.
- Наличие работающей БД в Compose само по себе не включает интеграционные тесты. URL нужно передать явно, причём БД должна быть доступна из среды запуска тестов. Порт основной БД Compose на хост не опубликован.
- При заданной `TEST_DATABASE_URL` нужен локальный Goose. `make integration` устанавливает его и запускает пакеты хранилища и приложения с `-race -count=1`.
- Даже `make integration` не подтверждает проверку БД, если `TEST_DATABASE_URL` отсутствует: соответствующие тесты будут пропущены.

Для просмотра реально выполняемых и пропущенных тестов можно запустить `go test -v -count=1 ./...`. Перед запуском с PostgreSQL требуется `make goose-install` и подключение к отдельной тестовой БД; для `-race` также нужен C-компилятор.

В текущем прогоне интеграционные тесты не запускались. При подготовке документации из теста остановки удалена устаревшая проверка `/readyz`, которого больше нет в API; после этой правки тесты не запускались.
