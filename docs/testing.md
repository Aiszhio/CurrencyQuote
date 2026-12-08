# Запросы для ручной проверки

Адрес: `http://localhost:8080`. POST отправлять с `Content-Type: application/json`; у GET тела нет. `<ID1>`, `<ID2>` заменять UUID из ответов. При новом прогоне менять префикс ключей `manual-...`.

## TC-01. Создание обновления

1. `POST /update`, заголовок `Idempotency-Key: manual-01`:

```json
{"pair":"EUR/MXN"}
```

2. Сохранить полученный `id` как `ID1`.

Ожидается: `202`, `Location: /by-id?id=<ID1>`. В ответе есть `id`, `pair`, `status`, `created_at`. Статус может сразу оказаться завершённым.

## TC-02. Получение по ID

1. Выполнить после TC-01:

```http
GET /by-id?id=<ID1>
```

2. Повторять GET до `succeeded` или `failed`.

Ожидается при рабочем поставщике: `200`, `succeeded`, строка `price`, поля `provider_date` и `updated_at`. Сохранить ответ для сравнения в TC-07.

## TC-03. Последний успешный курс пары

После успешного TC-02, до других обновлений этой пары:

```http
GET /by-pair?pair=EUR%2FMXN
```

Ожидается: `200`, ID, цена и время совпадают с операцией `ID1`.

## TC-04. Повтор ключа и пары

1. Повторить `POST /update` с ключом из TC-01: `Idempotency-Key: manual-01`.

```json
{"pair":"EUR/MXN"}
```

2. Сравнить ответ с TC-01/TC-02.

Ожидается: `202`, прежние `ID1` и `created_at`. Завершённый результат не изменился.

## TC-05. Один ключ с другой парой

`POST /update`, уже занятый ключ `Idempotency-Key: manual-01`:

```json
{"pair":"USD/MXN"}
```

Ожидается: `409`; операция `ID1` не меняется.

## TC-06. Два запроса без ключа

Дважды отправить `POST /update` без заголовка `Idempotency-Key`:

```json
{"pair":"EUR/MXN"}
```

Ожидается: два ответа `202`, разные ID. Заголовок нужно убрать, а не передать пустым.

## TC-07. Новое обновление и история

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

## TC-08. Все шесть пар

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

## TC-09. Некорректные пары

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

## TC-10. Неверный JSON, поле или тип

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

## TC-11. Ограничения ключа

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

## TC-12. Неверный и неизвестный ID

| Запрос | Ожидается |
|---|---|
| `GET /by-id?id=abc` | `400` |
| `GET /by-id` | `400` |
| `GET /by-id?id=00000000-0000-4000-8000-000000000001` | `404`, если такого ID нет в БД |

## TC-13. Неверная пара и отсутствие курса

| Запрос | Ожидается |
|---|---|
| `GET /by-pair?pair=EUR%2FEUR` | `400` |
| `GET /by-pair?pair=GBP%2FMXN` | `400` |
| `GET /by-pair` | `400` |
| `GET /by-pair?pair=USD%2FEUR` | `404` только при отсутствии успешной истории этой пары |

Последний вариант выполнять до обновлений выбранной пары, например до TC-08. Уже существующую историю не удалять ради этой проверки.

## TC-14. Новая операция pending

Условие: управляемый поставщик через `PROVIDER_URL`, который может удержать ответ. Для ручной проверки задать достаточно большой `PROVIDER_TIMEOUT`. Настройка такого поставщика выполняется отдельно.

1. `GET /by-pair?pair=EUR%2FMXN` — убедиться в наличии успеха и сохранить его ID как `ID_A`.
2. Удерживать следующий ответ поставщика.
3. `POST /update`, `Idempotency-Key: manual-pending-01`:

```json
{"pair":"EUR/MXN"}
```

4. Сохранить новый ID как `ID_B`. `GET /by-id?id=<ID_B>` — ожидается `pending`.
5. `GET /by-pair?pair=EUR%2FMXN` — ожидается прежний `ID_A`.
6. Разрешить поставщику вернуть HTTP `200` с телом:

```json
[
  {"base":"EUR","quote":"MXN","date":"2026-12-08","rate":22.5}
]
```

7. Дождаться `succeeded` по `ID_B`. Снова выполнить GET по паре и по `ID_A`.

Ожидается: по паре возвращается `ID_B`, старый результат `ID_A` не изменился.

## TC-15. Ошибка поставщика и повтор failed

Условие: есть предыдущий успешный курс; управляемый поставщик возвращает HTTP `503` во всех попытках.

1. Сохранить текущий ответ `GET /by-pair?pair=EUR%2FMXN`.
2. `POST /update`, `Idempotency-Key: manual-failed-01`:

```json
{"pair":"EUR/MXN"}
```

3. По новому ID дождаться ответа `200`, `status: failed`, непустого `failure`.
4. Выполнить GET по паре — ожидается прежний успешный результат.
5. Вернуть поставщику корректный ответ `200`, например из TC-14.
6. Повторить POST с `manual-failed-01` и тем же JSON — ожидается `202`, прежние ID и failed, нового получения курса нет.
7. Отправить тот же JSON с `Idempotency-Key: manual-failed-02` — ожидается новый ID и последующий успех.

## TC-16. Дата поставщика и порядок сохранения

Условие: управляемый поставщик. Для обоих POST тело:

```json
{"pair":"EUR/MXN"}
```

1. Для первого обновления настроить ответ поставщика `200`:

```json
[
  {"base":"EUR","quote":"MXN","date":"2026-12-08","rate":20.5}
]
```

2. `POST /update`, ключ `manual-order-01`. Сохранить ID как `ID_A`, дождаться успеха.
3. Для следующего обновления настроить ответ `200` с более старой датой:

```json
[
  {"base":"EUR","quote":"MXN","date":"2026-01-01","rate":19.25}
]
```

4. `POST /update`, ключ `manual-order-02`. Сохранить ID как `ID_B`, дождаться успеха.
5. Выполнить `GET /by-pair?pair=EUR%2FMXN` и `GET /by-id?id=<ID_A>`.

Ожидается: по паре возвращается `ID_B`, дата `2026-01-01`, цена численно равна `19.25`; старый `ID_A` не изменился. Цена — строка, PostgreSQL может дополнить её дробную часть нулями.

## TC-17. Точность и проверка курса

Условие: управляемый поставщик. Настроить ответ `200`:

```json
[
  {"base":"EUR","quote":"MXN","date":"2026-12-08","rate":20.123456789012345678}
]
```

1. `POST /update`, `Idempotency-Key: manual-precision-01`:

```json
{"pair":"EUR/MXN"}
```

2. Дождаться успеха по ID, затем выполнить GET по паре.

Ожидается в обоих ответах: `"price":"20.123456789012345678"` без потери цифр.

Отдельно для каждого варианта ниже изменить ответ поставщика, отправить тот же POST с новым ключом и дождаться завершения. Неверный ответ должен повторяться во всех попытках.

| Изменение ответа поставщика | Ожидается по ID |
|---|---|
| `rate: 0` | `failed` |
| `rate: -1` | `failed` |
| `rate: 0.0000000000000000001` | `failed` |
| `date: "2026-02-30"` | `failed` |
| `base: "USD"` при запросе EUR/MXN | `failed` |
| Повреждённый JSON, например `[` | `failed` |

## TC-18. Конкурентный повтор ключа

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

## TC-19. Перезапуск с pending

Условие: управляемый поставщик удерживает ответ в пределах увеличенного `PROVIDER_TIMEOUT`.

1. `POST /update`, `Idempotency-Key: manual-restart-01`:

```json
{"pair":"EUR/MXN"}
```

2. Сохранить ID. Через `GET /by-id?id=<ID>` убедиться в `pending`.
3. Остановить приложение:

```bash
docker compose stop quotes
```

4. Настроить поставщика на корректный ответ `200`, например из TC-14.
5. Запустить приложение:

```bash
docker compose start quotes
```

6. Повторять GET по исходному ID, не отправляя новый POST.

Ожидается: операция завершается `succeeded`, ID сохраняется.

## TC-20. Сбой БД при сохранении результата

Условие: управляемый поставщик удерживает ответ.

1. `POST /update`, `Idempotency-Key: manual-db-retry-01`:

```json
{"pair":"EUR/MXN"}
```

2. Сохранить ID и через GET убедиться в `pending`.
3. Остановить БД:

```bash
docker compose stop postgres
```

4. Разрешить поставщику вернуть корректный ответ `200` из TC-14.
5. Посмотреть логи: ожидаются ошибки сохранения и повторы. GET при недоступной БД возвращает `503`.

```bash
docker compose logs -f quotes
```

6. В другом терминале вернуть БД:

```bash
docker compose start postgres
```

7. Повторять `GET /by-id?id=<ID>`, не отправляя новый POST.

Ожидается: исходная операция становится `succeeded` после восстановления БД.
