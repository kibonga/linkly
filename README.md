# linkly

> A polyglot URL shortener with click analytics, built as a hands-on lab for learning **Kubernetes** from a developer's point of view.

![status](https://img.shields.io/badge/status-phase%200-lightgrey)
![k8s](https://img.shields.io/badge/kubernetes-kind-326CE5?logo=kubernetes&logoColor=white)
![go](https://img.shields.io/badge/Go-00ADD8?logo=go&logoColor=white)
![node](https://img.shields.io/badge/Node.js%20%2F%20TS-339933?logo=nodedotjs&logoColor=white)
![python](https://img.shields.io/badge/Python-3776AB?logo=python&logoColor=white)

The domain is deliberately boring. The point is the platform: every Kubernetes concept (pods, probes, labels, ConfigMaps/Secrets, Services, Ingress/Gateway API, Deployments, StatefulSets, CronJobs, PVCs, TLS/mTLS) gets introduced on a system where services written in different languages actually talk to each other, synchronously over HTTP and asynchronously over a message bus. Everything runs locally on [kind](https://kind.sigs.k8s.io/) and is observed with [k9s](https://k9scli.io/).

## Architecture

```mermaid
flowchart LR
    user([Browser]) -->|linkly.localhost| ingress[Ingress / Gateway]

    ingress -->|/ , /api| web["web<br/>Node / TS"]
    ingress -->|/r/:code| shortener["shortener<br/>Go"]

    web -->|HTTP| shortener
    web -->|HTTP| stats["stats-api<br/>Python / FastAPI"]

    shortener --> redis[(Redis<br/>cache)]
    shortener --> pg[(Postgres)]
    shortener -->|click event| nats{{NATS JetStream}}

    nats --> worker["analytics-worker<br/>Python"]
    worker --> pg
    stats --> pg

    report["report<br/>Python CronJob"] --> pg
```

| Component | Language | Responsibility | Kubernetes shape (target) |
|---|---|---|---|
| `web` | Node / TypeScript | UI + backend-for-frontend | Deployment, Service, Ingress |
| `shortener` | Go | create short links, redirect, publish click events | Deployment, Service |
| `analytics-worker` | Python | consume click events, write aggregates | Deployment (no Service) |
| `stats-api` | Python / FastAPI | serve aggregates for charts | Deployment, Service |
| `report` | Python | daily report | CronJob |
| Postgres | — | persistent data | StatefulSet + PVC, hand-written |
| Redis | — | redirect cache | Deployment, Service |
| NATS JetStream | — | message bus | Helm chart (StatefulSet + PVC) |

## Roadmap

Each phase introduces one group of Kubernetes concepts. The detailed tickets with acceptance criteria are in [`docs/backlog.md`](docs/backlog.md).

| Phase | What gets built | Kubernetes concepts | Status |
|---|---|---|---|
| 0 | Services run locally with `docker compose`; health endpoints, graceful shutdown | — | ⬜ |
| 1 | Every service as a bare Pod on a multi-node kind cluster | Pod, Namespace, image loading | ⬜ |
| 2 | Health checks, init containers, resource requests/limits | liveness / readiness / startup probes, QoS | ⬜ |
| 3 | Consistent labeling, dev and prod namespaces | labels, selectors, annotations | ⬜ |
| 4 | Zero hard-coded config or credentials | ConfigMap, Secret, Downward API | ⬜ |
| 5 | Service discovery over DNS, external access | Service, EndpointSlice, Ingress / Gateway API | ⬜ |
| 6 | Zero-downtime rolling updates and rollbacks | ReplicaSet, Deployment | ⬜ |
| 7 | Stateful and batch workloads | StatefulSet, Job, CronJob, DaemonSet | ⬜ |
| 8 | Data survives pod deletion | PersistentVolume, PVC, StorageClass | ⬜ |
| 9 | Packaging and operations | Kustomize, Helm, HPA, RBAC | ⬜ |
| 10 | Encryption and identity between everything | cluster PKI, own CA, TLS at the edge, mTLS (by hand → cert-manager → service mesh) | ⬜ |

## Ground rules

1. **Hand-written YAML first.** Helm is used only for third-party software (NATS) until phase 9, when the project gets its own chart.
2. **Break it, then fix it.** Every phase includes failure drills (wrong selector, failing probe, OOM kill, missing Secret, bad certificate...). Each one is logged in [`docs/drills.md`](docs/drills.md) as *symptom → mechanism → command that proved it*.
3. **Thin services.** Roughly 100–200 lines each. If a service grows beyond that, it's an application project, not a Kubernetes one.
4. **Dedicated cluster.** A kind cluster named `linkly`, with ingress port mappings defined at creation time.

## Getting started

> 🚧 Phase 0 is in progress. Run instructions will land here as the phases are completed.

Prerequisites:

- [Docker](https://docs.docker.com/get-docker/)
- [kind](https://kind.sigs.k8s.io/docs/user/quick-start/#installation), [kubectl](https://kubernetes.io/docs/tasks/tools/)
- [k9s](https://k9scli.io/topics/install/), [Helm](https://helm.sh/docs/intro/install/) (from phase 7)
- Go, Node.js, Python 3 for local development

## Repository layout

```
services/
  shortener/          Go
  web/                Node / TypeScript
  analytics-worker/   Python
  stats-api/          Python / FastAPI
  report/             Python
deploy/
  base/               hand-written manifests
  overlays/           kustomize dev / prod (phase 9)
kind/cluster.yaml     cluster config with ingress port mappings
docs/
  backlog.md          phases broken into tickets with acceptance criteria
  drills.md           failure drill log
Makefile              build, load images into kind, apply, drills
```

The layout is the plan. Directories appear as the phases that need them begin.

## Notes

- **Ingress controller:** the community `ingress-nginx` project was retired in March 2026 (no further releases or security fixes). Phase 5 will use Traefik or a Gateway API implementation such as Envoy Gateway instead.
- `docs/` is written in Serbian, since it doubles as my study notes.
