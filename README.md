# linkly

URL shortener sa analitikom: poliglot mikroservisi (Go, Node/TS, Python) na lokalnom `kind` klasteru. Domen je namerno jednostavan, cilj je učenje Kubernetes-a (Pod, probe, labele, ConfigMap/Secret, Service, Ingress/Gateway API, Deployment, StatefulSet, CronJob, PVC), uz `k9s` za posmatranje.

## Arhitektura

```
                 Ingress / Gateway (linkly.localhost)
                 /                 \
          /  (UI, API)          /r/<code> (redirect)
               |                     |
        web  [Node/TS] ──HTTP──► shortener [Go] ──► Postgres (StatefulSet + PVC)
           │                         │   └──────► Redis (keš)
           │                         │ publish "click" event
           │                         ▼
           │                   NATS JetStream
           │                         │ consume
           │                         ▼
           │               analytics-worker [Python] ──► Postgres (agregati)
           │
           └──HTTP──► stats-api [Python/FastAPI] ──► Postgres (čitanje agregata)

        report [Python, CronJob]: jednom dnevno čita agregate i pravi izveštaj
```

| Servis | Jezik | Uloga | k8s objekat (cilj) |
|---|---|---|---|
| `web` | Node/TS | UI + BFF, spaja pozive ka shortener i stats-api | Deployment + Service + Ingress |
| `shortener` | Go | kreira kratke linkove, redirect, objavljuje click event | Deployment + Service |
| `analytics-worker` | Python | troši click evente iz NATS-a, upisuje agregate | Deployment (bez Service-a) |
| `stats-api` | Python/FastAPI | čita agregate za grafikone | Deployment + Service |
| `report` | Python | dnevni izveštaj | CronJob |
| Postgres | — | trajni podaci | StatefulSet + PVC (ručno pisan) |
| Redis | — | keš za redirect | Deployment + Service |
| NATS JetStream | — | message bus | Helm chart (StatefulSet + PVC) |

## Faze

Razbijeno na tikete sa DoD: [docs/backlog.md](docs/backlog.md). Svaka faza je praktična vežba za odgovarajući modul Kubernetes teme (KIA = "Kubernetes in Action", 2. izd.).

| Faza | Šta gradim | k8s objekti | Modul / KIA pogl. | Status |
|---|---|---|---|---|
| 0 | Servisi rade lokalno u `docker compose`, svaki ima `/healthz` i `/ready` | — | — | ⬜ |
| 1 | Svaki servis kao goli Pod, `kind load docker-image`, `kubectl port-forward` | Pod, Namespace | 1 (3, 4) | ⬜ |
| 2 | Probe, init kontejner koji čeka Postgres, requests/limits | liveness/readiness/startup, initContainers | 2 (5, 6) | ⬜ |
| 3 | Labele `app`, `tier`, `lang`; namespace-i `linkly-dev` / `linkly-prod` | labels, selectors | 3 (7) | ⬜ |
| 4 | Nijedan URL ni lozinka nisu hardkodovani | ConfigMap, Secret, env, volume mount | 4 (8, 9) | ⬜ |
| 5 | Otkrivanje servisa preko DNS-a, spoljni ulaz | Service (ClusterIP), Ingress / Gateway API | 5 (11, 12, 13) | ⬜ |
| 6 | Pod → Deployment, rolling update v1→v2, rollback | ReplicaSet, Deployment | 6 (14, 15) | ⬜ |
| 7 | Postgres kao StatefulSet, worker Deployment, report CronJob, NATS preko Helm-a | StatefulSet, Job/CronJob, (DaemonSet) | 7 (16–18) | ⬜ |
| 8 | Podaci preživljavaju brisanje pod-a | PV, PVC, StorageClass | 8 (10) | ⬜ |
| + | Kustomize overlays dev/prod, sopstveni Helm chart, HPA, RBAC za worker | | van knjige | ⬜ |
| 10 | TLS i mTLS: PKI klastera, sopstveni CA, TLS na ingress-u, mTLS između servisa, cert-manager, service mesh | Secret `kubernetes.io/tls`, cert-manager `Issuer`/`Certificate` | van knjige (L-1001 posle modula 1) | ⬜ |

## Pravila

1. **YAML ručno do faze 6.** Helm samo za tuđi softver (NATS) i kao završna vežba (sopstveni chart).
2. **Svaka faza ima drill pokvari → popravi**, posmatran u `k9s`. Zapis u [docs/drills.md](docs/drills.md): simptom → mehanizam → komanda kojom je potvrđeno.
3. **Servisi su tanki** (~100–200 linija). Ako raste preko toga, gradim aplikaciju umesto da učim k8s.
4. **Poseban kind klaster `linkly`** (ne `kia` iz knjige), sa port mapping-om za ingress zadatim pri kreiranju.
5. **Ingress controller:** community ingress-nginx je penzionisan (bez release-a i security fix-eva posle marta 2026). Izbor pri fazi 5: Traefik ili Gateway API implementacija (npr. Envoy Gateway).

## Struktura (planirana)

```
services/{web,shortener,analytics-worker,stats-api,report}/   # kod + Dockerfile
deploy/base/          # goli YAML po fazama
deploy/overlays/      # kasnije: kustomize dev/prod
kind/cluster.yaml     # extraPortMappings 80/443
Makefile              # build, kind-load, apply, drill-*
docs/drills.md        # dnevnik pokvari → popravi
```
