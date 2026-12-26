# smtrack-fcm-service

Reads the notifications the SMtrack v2 backend publishes to RabbitMQ and sends them
as push notifications through Firebase Cloud Messaging (project `thanes-app`).

```
box / legacy system → backend → fcm_notification_queue → fcm-service → FCM condition → app
```

Notifications synced from the legacy system take the same path: the backend creates
them like its own, so they need nothing here.

## Input

Queue `fcm_notification_queue` (durable, no arguments — the backend declares it the
same way), NestJS envelope:

```json
{"pattern":"fcm-push","data":{"serial":"…","deviceName":"…","tenantId":"…","departmentId":"…","notification":{"title":"PROBE1/TEMP/OVER/9.5","body":"…"},
 "data":{"serial":"…","notificationId":"…","probe":"1","probeId":"…"}}}
```

The push headline is the box's name (or serial) and its text is the message code in
Thai (`internal/message/title.go`), or `body` for an unknown code. `data` is passed
through.

## Recipients

One send with an FCM condition, so a phone gets one push. The app subscribes by role:

| Role | Topic |
|---|---|
| SUPER | `scope_all` |
| SERVICE | `scope_service` (not the `DEV_TENANT_ID` tenant) |
| ADMIN, LEGACY_ADMIN | `tenant_{tenantId}` |
| GUEST | `tenant_TID-DEMO-APP` |
| others | `dept_{departmentId}` for each department |

Door alerts go to the same names with `-door`. A box that is not installed reaches
only `scope_all` and `scope_service`. FCM does not check who subscribes to a topic.

## Delivery

Messages are sent one at a time in queue order (prefetch 1): the next one is taken
only after the current one is acked or dead-lettered. A message being retried holds
back the queue, at worst about 65 s. Order holds only with one consumer, so run one
replica; pods overlapping in a rolling update can still reorder. It is the order of
sending to FCM, which does not guarantee the order of arrival on a phone.

| Case | What happens |
|---|---|
| FCM accepted it | ack |
| Temporary error | 4 retries (1, 2, 4, 8 s), then dead letter |
| Invalid message or permanent FCM error | dead letter (`fcm_notification_queue_dlq`) |
| Shutdown or lost connection | message stays on the queue |

Delivery is at least once. Repeats of a `notificationId` are skipped only within one
process. A long FCM outage moves messages to the dead letter queue; moving them back
sends old alerts, so decide per case.

## Run

```bash
cp .env.example .env    # fill in, then:
set -a; . ./.env; set +a
go run ./cmd/fcm-service
```

The service refuses to start if the key file belongs to another Firebase project.
`GET /healthz` = process alive, `GET /readyz` = consuming.

## Test

```bash
go test ./...
RABBITMQ_TEST_URL=amqp://… go test -tags e2e ./...   # real broker, own temporary queues
```

## Deploy

Manifest: `smtrack-v2/fcm-service.yaml` in the gitops repository. Before adding it to
`kustomization.yaml`:

1. Firebase console, project `thanes-app`: create a service account key and check that
   the APNs authentication key is uploaded.
2. Create the secret:
   ```bash
   kubectl -n smtrack create secret generic smtrack-fcm-service-secrets \
     --from-literal=RABBITMQ_URL='amqp://…' \
     --from-file=service-account.json=./service-account.json
   ```
3. Publish the image: push a version tag (`git tag -a 1.0.0 -m 1.0.0 && git push origin 1.0.0`).
   CI runs only for tags.
4. Once the pod is ready and the queue is empty, set `NOTIFICATION_PUSH_ENABLED: "true"`
   in the backend ConfigMap and restart the backend.
