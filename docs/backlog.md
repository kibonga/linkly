# Backlog

The project is broken into epics (phases) and tickets, like a real project. Every ticket has a **DoD** (definition of done): a verifiable criterion, not "kind of works". Tickets are done one at a time, and their status is tracked here: ⬜ / 🔄 / ✅.

Conventions:
- ID: `L-<phase><number>`, e.g. `L-003`, `L-104`.
- One branch per ticket or per epic (`feat/L-003-shortener`), merged into `main` once the DoD is met.
- **Prerequisite** = what has to be read or done before starting. "KIA" = *Kubernetes in Action*, 2nd edition (Lukša, Conner). Epics 1+ don't start before the matching chapters are studied.
- **Hint** gives a direction, not a solution.

---

## Epic 0: Services locally (no Kubernetes)

**Goal:** the three core services run in `docker compose` and talk to each other. After this epic the code barely changes; everything else is Kubernetes.
**Prerequisite:** none.

| ID | Ticket | DoD | Status |
|---|---|---|---|
| L-001 | Repo skeleton | Directories `services/{shortener,web,analytics-worker}`, `deploy/`, `kind/`; a `Makefile` with empty `build`, `up`, `down` targets. | ✅ |
| L-002 | Service contracts | `docs/contracts.md`: shortener HTTP API (`POST /api/links`, `GET /r/{code}`, `GET /api/links/{code}`), click event format (JSON fields), NATS subject. Written before any code. | ✅ |
| L-003 | `shortener` (Go) | `POST /api/links` returns a code; `GET /r/{code}` returns `302`; data in Postgres; Redis cache for redirects (cache-aside); `/healthz` and `/ready`; all settings from env vars. | ✅ |
| L-004 | Click event from shortener | Every redirect publishes an event to NATS JetStream; the redirect neither waits nor fails when NATS is unavailable (it logs the error). | ✅ |
| L-005 | `analytics-worker` (Python) | Durable JetStream consumer; writes click counts per code per day to Postgres; acks only after the write; `/healthz` and `/ready` on a small HTTP port. | ✅ |
| L-006 | `web` (Node/TS) | Form to shorten a link (calls shortener), page with click counts; shortener address from env; `/healthz` and `/ready`. | ✅ |
| L-007 | Dockerfile per service | Multi-stage build; Go image < 30 MB; does not run as root (`USER`); `docker images` output recorded in the PR/commit. | 🔄 |
| L-008 | `docker-compose.yaml` | `make up` starts Postgres, Redis, NATS and the 3 services; the full flow works: shorten a link → open `/r/{code}` → click count goes up in web. One-shot `db-init` (applies `deploy/sql/001_init.sql`) and `nats-init` (creates the `LINKLY_CLICKS` stream and the `analytics-worker` consumer) run before the apps start; schema and stream creation are removed from the services and `contracts.md` updated. | ✅ |
| L-009 | Graceful shutdown | On SIGTERM every service stops accepting new requests, finishes in-flight ones and exits with 0 in < 10 s. Verified with `docker stop` + `docker logs`. | 🔄 |
| L-010 | Health semantics | `/healthz` = process is alive (does not check dependencies); `/ready` = able to serve (Postgres/NATS reachable). Verified: stop Postgres in compose → `/ready` 503, `/healthz` 200. | 🔄 |

**Hints:**
- L-003: Go's standard `net/http` is enough (Go 1.22+ has method and path parameter patterns); `pgx` for Postgres, `go-redis`, `nats.go`.
- L-004: why must the redirect not wait for NATS? Think about what the user sees when the bus is down.
- L-005: what happens to an event if the worker dies between the write and the ack, and what if it dies before the write? Write the answer down in `contracts.md`.
- L-009: this is the foundation for rolling updates in Epic 6. Question for later: who sends SIGTERM in Kubernetes, and how long does it wait before SIGKILL?
- L-010: this is the foundation for Epic 2. Question: why would a liveness check that pings the database be a bad idea?

---

## Epic 1: First time on Kubernetes (bare Pods)

**Goal:** every service runs as a Pod in its own kind cluster; understand the path image → node → container.
**Prerequisite:** KIA ch. 3, 4; Epic 0.

| ID | Ticket | DoD | Status |
|---|---|---|---|
| L-101 | kind cluster `linkly` | `kind/kind-config.yaml` with 1 control-plane + 2 worker nodes and `extraPortMappings` for 80/443; `kind get clusters` shows `linkly`; context `kind-linkly`. | ✅ |
| L-102 | Images into the cluster | `make kind-load` loads all images; the commit message explains why `imagePullPolicy` and the `:latest` tag cause trouble. | ✅ |
| L-103 | Namespace `linkly` | Namespace manifest; k9s set up to show it (`:ns`). | ⬜ |
| L-104 | Dependencies as bare Pods | Postgres, Redis, NATS as Pods (temporarily, no Services): addressed by pod IP, with a note on why that is fragile. | ⬜ |
| L-105 | Services as bare Pods | 3 hand-written Pod manifests; `kubectl port-forward` to web, the full flow works. | ⬜ |
| L-106 | Exploring with k9s | For one pod: `describe` (events), logs, shell (`s`), which node it runs on; on the node (`docker exec` into the kind node) find the container with `crictl ps`. | ⬜ |

**Drills:** wrong image tag → `ImagePullBackOff`; delete a bare Pod → nothing brings it back; kill the process inside the container → kubelet restarts it (same pod, `RESTARTS` goes up).
**Epic question:** in the chain API server → scheduler → kubelet → containerd, who decided which node the pod runs on, and who pulled the image?

---

## Epic 2: Pod lifecycle and health

**Prerequisite:** KIA ch. 5, 6.

| ID | Ticket | DoD | Status |
|---|---|---|---|
| L-201 | Probes | Liveness → `/healthz`, readiness → `/ready`, startup probe for a slow-starting service; values justified in a manifest comment. | ⬜ |
| L-202 | Init container | `shortener` has an init container that waits for Postgres (or runs the schema migration); visible in k9s as `Init:0/1`. | ⬜ |
| L-203 | Resources | Requests/limits for every container; QoS class of every pod recorded (`Guaranteed` / `Burstable` / `BestEffort`). | ⬜ |
| L-204 | Graceful shutdown in Kubernetes | `terminationGracePeriodSeconds` and (if needed) `preStop`; verified that deleting a pod does not cut an in-flight request. | ⬜ |
| L-205 | Sidecar (optional) | A small log/metrics sidecar next to one service, sharing an `emptyDir` volume. | ⬜ |

**Drills:** readiness fails (stop Postgres) → `Running`, `0/1 READY`; memory limit too low → `OOMKilled` → `CrashLoopBackOff` (backoff interval grows); liveness that checks the database → restart storm when the database goes down.

---

## Epic 3: Labels, selectors, namespaces

**Prerequisite:** KIA ch. 7.

| ID | Ticket | DoD | Status |
|---|---|---|---|
| L-301 | Labeling scheme | Every object has `app.kubernetes.io/name`, `app.kubernetes.io/part-of=linkly`, `tier` (frontend/backend/data), `lang`. Described in `docs/labels.md`. | ⬜ |
| L-302 | Label queries | Commands recorded: all Python pods, all `tier=data`, everything that is not frontend; the same via k9s filters (`/`, `-l`). | ⬜ |
| L-303 | `linkly-dev` and `linkly-prod` | The same manifests applied to two namespaces (by copying for now; the ugliness is intentional and Epic 9 fixes it). | ⬜ |
| L-304 | Annotations | Labels vs annotations shown on an example (e.g. `git-sha`, owner description). | ⬜ |

**Drills:** a selector that matches nothing; a duplicated label that accidentally matches someone else's pods.

---

## Epic 4: Configuration

**Prerequisite:** KIA ch. 8, 9.

| ID | Ticket | DoD | Status |
|---|---|---|---|
| L-401 | ConfigMap | All non-secret parameters (addresses, ports, log level, cache TTL) come from ConfigMaps; no hard-coded values in service manifests. | ⬜ |
| L-402 | Secret | Postgres password in a Secret; the Secret manifest is not in git (generated by `make secrets` or `kubectl create secret`). | ⬜ |
| L-403 | env vs volume | One value as an env var, another as a file (e.g. a config file for web); documented what happens on a ConfigMap change in both cases. | ⬜ |
| L-404 | Downward API | Services log pod name, namespace and node (from the Downward API). | ⬜ |
| L-405 | Config rotation | ConfigMap change → how the service gets the new value (restart? reload?); written down. | ⬜ |

**Drills:** deleted Secret → `CreateContainerConfigError`; ConfigMap change: env does not see it, a mount does (after a delay); a `subPath` mount does not.
**Epic question:** why is a Secret base64-encoded rather than encrypted, and what does that mean for git?

---

## Epic 5: Networking

**Prerequisite:** KIA ch. 11, 12, 13.

| ID | Ticket | DoD | Status |
|---|---|---|---|
| L-501 | ClusterIP Services | Every service and dependency has a Service; addresses in ConfigMaps are DNS names (`shortener.linkly.svc.cluster.local`), not IPs. | ⬜ |
| L-502 | In-cluster DNS | From a debug pod (`nicolaka/netshoot` or `busybox`): `nslookup` of the short and full name; `resolv.conf` explained (search domains, `ndots`). | ⬜ |
| L-503 | Endpoints / EndpointSlice | For a Service, show which pod IPs are behind it and how the list changes when a pod is not ready. | ⬜ |
| L-504 | Choosing an ingress controller | Decision Traefik vs Gateway API (Envoy Gateway) written down with reasons (community ingress-nginx is retired). | ⬜ |
| L-505 | External access | `http://linkly.localhost/` → web, `/r/*` → shortener, from the host, without port-forward. | ⬜ |
| L-506 | Gateway API (if not chosen in L-504) | The same routing via `Gateway` + `HTTPRoute`; comparison with Ingress in 3 sentences. | ⬜ |
| L-507 | NetworkPolicy (optional) | Only shortener and worker may reach Postgres. Requires a CNI that enforces policies: check whether kindnet in your kind version does (newer versions should, unverified), and prove with a test that traffic is actually blocked. | ⬜ |

**Drills:** wrong selector in a Service → empty Endpoints → 503 at the ingress; wrong `targetPort`; `headless` Service: what DNS returns.

---

## Epic 6: Deployments and rollouts

**Prerequisite:** KIA ch. 14, 15.

| ID | Ticket | DoD | Status |
|---|---|---|---|
| L-601 | Pod → Deployment | All stateless services (web, shortener, worker, Redis) as Deployments; bare pod manifests removed. | ⬜ |
| L-602 | Scaling | Shortener at 3 replicas; shown that requests are spread (pod name in the response or log). | ⬜ |
| L-603 | Rolling update | Shortener v2 (visible difference, e.g. an `X-Version` header); rollout under a continuous `curl` loop: 0 errors. `maxSurge` / `maxUnavailable` justified. | ⬜ |
| L-604 | Rollback | Bad image → stuck rollout → `kubectl rollout undo`; revision history (`rollout history`). | ⬜ |
| L-605 | Multiple worker replicas | 3 worker replicas on the same durable consumer: each event processed exactly once (or written down why not). | ⬜ |

**Drills:** delete a Deployment's pod → the ReplicaSet brings it back (compare with Epic 1); rollout without a readiness probe → errors during the update; delete the ReplicaSet by hand.

---

## Epic 7: Stateful and batch workloads

**Prerequisite:** KIA ch. 16, 17, 18. Epic 8 (PVCs) can be done before or alongside.

| ID | Ticket | DoD | Status |
|---|---|---|---|
| L-701 | Postgres as a StatefulSet | Hand-written, headless Service, `volumeClaimTemplates`; pod name `postgres-0` stays stable after deletion. | ⬜ |
| L-702 | NATS via Helm | `helm install` of the official NATS chart with JetStream; `helm template` output compared with the hand-written Postgres StatefulSet (what the chart adds). | ⬜ |
| L-703 | `stats-api` (Python/FastAPI) | New service (Deployment + Service); web calls it for a chart. | ⬜ |
| L-704 | `report` CronJob | Once a day (every minute for testing) reads aggregates and logs a report; `concurrencyPolicy`, `successfulJobsHistoryLimit` set. | ⬜ |
| L-705 | Migration as a Job | The database schema is applied by a Job instead of an init container; written down which is better and why. | ⬜ |
| L-706 | DaemonSet (optional) | A small log agent per node; shown there is exactly one per node, including after adding a node. | ⬜ |

**Drills:** delete `postgres-0` → same name, same PVC; a failing Job → `backoffLimit`; a CronJob that runs longer than its interval.

---

## Epic 8: Persistent data

**Prerequisite:** KIA ch. 10.

| ID | Ticket | DoD | Status |
|---|---|---|---|
| L-801 | PVCs for Postgres and NATS | Data survives deleting the pod and the StatefulSet (but not the PVC); verified. | ⬜ |
| L-802 | StorageClass on kind | Explained which provisioner kind uses, where the data physically lives (on which node container) and what `reclaimPolicy` does. | ⬜ |
| L-803 | Without a PVC | The same Postgres with `emptyDir` → deleting the pod deletes the data; compared side by side. | ⬜ |

---

## Epic 9: Packaging and operations (beyond the book)

| ID | Ticket | DoD | Status |
|---|---|---|---|
| L-901 | Kustomize | `deploy/base` + `overlays/dev`, `overlays/prod` (replicas, resources, tag); copies from L-303 removed. | ⬜ |
| L-902 | Own Helm chart | Chart for the linkly services; `values-dev.yaml` / `values-prod.yaml`; `helm upgrade` and `helm rollback` tried out. | ⬜ |
| L-903 | HPA | metrics-server on kind; HPA for shortener on CPU; a load test (`hey` or `k6`) shows scaling up and down. | ⬜ |
| L-904 | RBAC | ServiceAccount for the worker with minimal permissions; shown what the default SA may and may not do (`kubectl auth can-i --as`). | ⬜ |
| L-905 | Observability (optional) | Prometheus metrics from at least one service, kube-prometheus-stack chart, one Grafana dashboard. | ⬜ |
| L-906 | Local dev loop (optional) | Tilt or Skaffold: code change → new pod without manual build/load/apply. | ⬜ |
| L-907 | Local image registry | A registry container next to kind (e.g. `localhost:5001`) that the nodes pull from, replacing `make kind-load`: images pushed with a unique tag (git SHA), pods reference `localhost:5001/linkly/<svc>:<sha>`, events show `Pulling` / `Successfully pulled` only on the node the pod was scheduled to. Explained how this differs from `kind load` (push to one place, nodes pull lazily, like a real registry) and why containerd on the nodes needs extra configuration to reach it (may require recreating the cluster). | ⬜ |

---

## Epic 10: TLS and mTLS

**Goal:** understand the chain of trust (CA → certificate → SAN → verification) and mTLS: first on the cluster's own PKI, then by hand on the services, then automated (cert-manager, service mesh).
**Prerequisite:** L-1001 after KIA ch. 3–4; L-1002…1006 after Epic 5 (Service DNS names = SANs); L-1007…1009 after Epic 9 (Helm).

| ID | Ticket | DoD | Status |
|---|---|---|---|
| L-1001 | Anatomy of the cluster PKI | For the kubeconfig client certificate, `apiserver.crt` and `apiserver-kubelet-client.crt` (in the kind node, `/etc/kubernetes/pki`): subject, issuer, SAN, validity; who proves identity to whom; chain of trust drawn. Explained how CN/O of the kubeconfig certificate become user/group for RBAC. | ⬜ |
| L-1002 | Own CA by hand | Root CA + server certificate for shortener with SAN = the Service DNS name (short and full), using `openssl` (or `step` / `cfssl`); explained why CN is not enough and what a SAN is. Keys stay out of git. | ⬜ |
| L-1003 | TLS at the ingress | `https://linkly.localhost` with the certificate from L-1002 in a `kubernetes.io/tls` Secret; browser / `curl` trust it only with the CA imported (`--cacert`). | ⬜ |
| L-1004 | Service-to-service TLS by hand | web → shortener over HTTPS; the client has the CA (ConfigMap) and verifies the server certificate. Exact error messages recorded for: wrong SAN, expired certificate, unknown CA. | ⬜ |
| L-1005 | mTLS by hand | Shortener requires a client certificate; only web and stats-api have a certificate signed by the CA; `curl` without one fails the handshake. Configuration in all three languages (Go `tls.Config`, Node `https` / `tls`, Python `ssl`). | ⬜ |
| L-1006 | TLS to dependencies | Postgres with `sslmode=verify-full`; NATS with TLS (optionally with client certificates). | ⬜ |
| L-1007 | cert-manager | The hand-made CA replaced by cert-manager (CA `Issuer`), certificates as `Certificate` objects with automatic renewal. Drill: short validity → watch the rotation; who notices the new certificate (env no, mount yes, process maybe only after a reload). | ⬜ |
| L-1008 | Service mesh mTLS | Linkerd (or Istio ambient) enables mTLS between pods without code changes; compared with L-1005: what the mesh took over, where the certificate lives (sidecar / node proxy), what the application no longer sees, how to verify traffic is really encrypted. | ⬜ |
| L-1009 | Rotation and expiry | What happens when a leaf expires vs when the CA expires; rotating the CA without downtime (bundle of old and new CA). | ⬜ |

**Drills:** wrong SAN; expired certificate; client without the CA; server sending a leaf without the intermediate; mTLS client without a certificate; rotated certificate while the process keeps the old one in memory.
**Epic question:** in every connection, who proves identity to whom, with what (which certificate, which CA), and where can I see it (`openssl s_client`, logs, k9s)?

---

## Done when

Epics 0–8 and 10 are complete; Epic 9 is a bonus.
