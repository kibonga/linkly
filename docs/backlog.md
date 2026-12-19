# Backlog

Projekat je razbijen na epove (faze) i tikete, kao pravi projekat. Svaki tiket ima **DoD** (definition of done): proverljiv kriterijum, bez "otprilike radi". Tiket se radi jedan po jedan, a status se ažurira ovde: ⬜ / 🔄 / ✅.

Konvencije:
- ID: `L-<faza><redni>`, npr. `L-003`, `L-104`.
- Grana po tiketu ili po epu (`feat/L-003-shortener`), merge u `main` kad je DoD ispunjen.
- **Preduslov** = šta iz knjige ili ranijih tiketa treba pre početka. Epovi 1+ ne kreću pre teorije i kviza odgovarajućeg modula.
- **Hint** je pravac, ne rešenje. Kad zapneš, traži sledeći hint.

---

## Ep 0: Servisi lokalno (bez k8s)

**Cilj:** tri osnovna servisa rade u `docker compose` i komuniciraju. Posle ovog epa kod se skoro ne menja, sve ostalo je k8s.
**Preduslov:** ništa, može paralelno sa KIA pogl. 2–3.

| ID | Tiket | DoD | Status |
|---|---|---|---|
| L-001 | Skelet repoa | Folderi `services/{shortener,web,analytics-worker}`, `deploy/`, `kind/`; `Makefile` sa praznim target-ima `build`, `up`, `down`. | ⬜ |
| L-002 | Ugovor između servisa | `docs/contracts.md`: HTTP API shortener-a (`POST /api/links`, `GET /r/{code}`, `GET /api/links/{code}`), format click eventa (JSON polja), NATS subject. Napisano pre koda. | ⬜ |
| L-003 | `shortener` (Go) | `POST /api/links` vraća kod; `GET /r/{code}` vraća `302`; podaci u Postgres-u; Redis keš za redirect (cache-aside); `/healthz` i `/ready`; sva podešavanja iz env-a. | ⬜ |
| L-004 | Click event iz shortener-a | Svaki redirect objavljuje event na NATS JetStream; redirect ne čeka i ne pada ako je NATS nedostupan (loguje grešku). | ⬜ |
| L-005 | `analytics-worker` (Python) | Durable consumer na JetStream-u; upisuje brojač klikova po kodu i danu u Postgres; ack tek posle upisa; `/healthz` i `/ready` na malom HTTP portu. | ⬜ |
| L-006 | `web` (Node/TS) | Forma za skraćivanje (zove shortener), stranica sa brojem klikova; adresa shortener-a iz env-a; `/healthz` i `/ready`. | ⬜ |
| L-007 | Dockerfile za svaki servis | Multi-stage build; Go image < 30 MB; ne radi kao root (`USER`); `docker images` izlaz zapisan u PR/commit. | ⬜ |
| L-008 | `docker-compose.yaml` | `make up` digne Postgres, Redis, NATS i 3 servisa; ceo tok radi: skrati link → otvori `/r/{code}` → broj klikova se poveća u web-u. | ⬜ |
| L-009 | Graceful shutdown | Svaki servis na SIGTERM prestaje da prima nove zahteve, završi tekuće i izađe sa 0 u roku < 10 s. Provereno sa `docker stop` + `docker logs`. | ⬜ |
| L-010 | Health semantika | `/healthz` = proces živ (ne proverava zavisnosti); `/ready` = može da služi (Postgres/NATS dostupni). Provereno: ugasi Postgres u compose → `/ready` 503, `/healthz` 200. | ⬜ |

**Hint-ovi:**
- L-003: za Go je dovoljan `net/http` iz standardne biblioteke (Go 1.22+ ima pattern-e sa metodom i path parametrima), `pgx` za Postgres, `go-redis`, `nats.go`.
- L-004: zašto redirect ne sme da čeka NATS? Razmisli šta korisnik vidi ako bus padne.
- L-005: šta se desi sa eventom ako worker umre između upisa i ack-a, a šta ako umre pre upisa? Zapiši odgovor u `contracts.md`.
- L-009: ovo je osnova za rolling update u Epu 6. Pitanje za kasnije: ko šalje SIGTERM u k8s-u i koliko čeka pre SIGKILL-a?
- L-010: ovo je osnova za Ep 2. Pitanje: zašto bi liveness koji proverava bazu bio loša ideja?

---

## Ep 1: Prvi put na k8s (goli Pod-ovi)

**Cilj:** svaki servis radi kao Pod u sopstvenom kind klasteru; razumem put image → node → kontejner.
**Preduslov:** Modul 1 (KIA pogl. 3, 4), Ep 0.

| ID | Tiket | DoD | Status |
|---|---|---|---|
| L-101 | kind klaster `linkly` | `kind/cluster.yaml` sa 1 control-plane + 2 worker node-a i `extraPortMappings` za 80/443; `kind get clusters` pokazuje `linkly`; context `kind-linkly`. | ⬜ |
| L-102 | Image-i u klaster | `make kind-load` učita sve image-e; objašnjeno u commit poruci zašto `imagePullPolicy` i tag `:latest` prave problem. | ⬜ |
| L-103 | Namespace `linkly` | Manifest za namespace; k9s podešen da ga prikazuje (`:ns`). | ⬜ |
| L-104 | Zavisnosti kao goli Pod-ovi | Postgres, Redis, NATS kao Pod-ovi (privremeno, bez Service-a): adrese preko pod IP-a, zapisano zašto je to krhko. | ⬜ |
| L-105 | Servisi kao goli Pod-ovi | 3 Pod manifesta pisana ručno; `kubectl port-forward` na web, ceo tok radi. | ⬜ |
| L-106 | Istraživanje u k9s | Za jedan pod: `describe` (events), logs, shell (`s`), na kom je node-u; na node-u (`docker exec` u kind node) nađen kontejner sa `crictl ps`. | ⬜ |

**Drill:** pogrešan image tag → `ImagePullBackOff`; obriši goli Pod → niko ga ne vraća; ubij proces u kontejneru → kubelet ga restartuje (isti pod, `RESTARTS` raste).
**Pitanje epa:** ko je u lancu API server → scheduler → kubelet → containerd odlučio na kom node-u je pod i ko je povukao image?

---

## Ep 2: Pod životni ciklus i zdravlje

**Preduslov:** Modul 2 (KIA pogl. 5, 6).

| ID | Tiket | DoD | Status |
|---|---|---|---|
| L-201 | Probe | Liveness → `/healthz`, readiness → `/ready`, startup proba za servis sa sporim startom; vrednosti obrazložene u komentaru manifesta. | ⬜ |
| L-202 | Init kontejner | `shortener` ima init kontejner koji čeka Postgres (ili radi migraciju šeme); vidljivo u k9s kao `Init:0/1`. | ⬜ |
| L-203 | Resursi | Requests/limits za svaki kontejner; QoS klasa svakog poda zapisana (`Guaranteed`/`Burstable`/`BestEffort`). | ⬜ |
| L-204 | Graceful shutdown u k8s-u | `terminationGracePeriodSeconds` i (po potrebi) `preStop`; provereno da brisanje poda ne prekida zahtev u toku. | ⬜ |
| L-205 | Sidecar (opciono) | Mali log/metrics sidecar uz jedan servis, deli volume `emptyDir`. | ⬜ |

**Drill:** readiness pada (ugasi Postgres) → `Running`, `0/1 READY`; premali memory limit → `OOMKilled` → `CrashLoopBackOff` (backoff interval raste); liveness koji proverava bazu → restart oluja kad baza padne.

---

## Ep 3: Labele, selektori, namespace-i

**Preduslov:** Modul 3 (KIA pogl. 7).

| ID | Tiket | DoD | Status |
|---|---|---|---|
| L-301 | Šema labela | Svi objekti imaju `app.kubernetes.io/name`, `app.kubernetes.io/part-of=linkly`, `tier` (frontend/backend/data), `lang`. Opisano u `docs/labels.md`. | ⬜ |
| L-302 | Upiti po labelama | Komande zapisane: svi Python pod-ovi, svi `tier=data`, sve što nije frontend; isto preko k9s filtera (`/`, `-l`). | ⬜ |
| L-303 | `linkly-dev` i `linkly-prod` | Isti manifesti primenjeni u dva namespace-a (za sada kopiranjem, ružnoća je namerna: rešava je Ep 9). | ⬜ |
| L-304 | Annotations | Razlika labela vs anotacija na primeru (npr. `git-sha`, opis vlasnika). | ⬜ |

**Drill:** selector koji ne pogađa ništa; dupla labela koja slučajno pogađa tuđe pod-ove.

---

## Ep 4: Konfiguracija

**Preduslov:** Modul 4 (KIA pogl. 8, 9).

| ID | Tiket | DoD | Status |
|---|---|---|---|
| L-401 | ConfigMap | Svi ne-tajni parametri (adrese, portovi, log level, TTL keša) iz ConfigMap-a; u manifestima servisa nema hardkodovanih vrednosti. | ⬜ |
| L-402 | Secret | Lozinka za Postgres u Secret-u; Secret manifest nije u git-u (generiše se `make secrets` ili `kubectl create secret`). | ⬜ |
| L-403 | env vs volume | Jedna vrednost kao env, druga kao fajl (npr. config fajl za web); dokumentovano šta se desi pri izmeni ConfigMap-e u oba slučaja. | ⬜ |
| L-404 | Downward API | Servisi loguju ime poda, namespace i node (iz Downward API-ja). | ⬜ |
| L-405 | Rotacija konfiguracije | Promena ConfigMap-e → kako servis dobija novu vrednost (restart? reload?); zapisano. | ⬜ |

**Drill:** obrisan Secret → `CreateContainerConfigError`; izmena ConfigMap-e: env ne vidi promenu, mount vidi (posle kašnjenja); `subPath` mount ne vidi.
**Pitanje epa:** zašto je Secret base64, a ne šifrovan, i šta to znači za git?

---

## Ep 5: Mreža

**Preduslov:** Modul 5 (KIA pogl. 11, 12, 13).

| ID | Tiket | DoD | Status |
|---|---|---|---|
| L-501 | ClusterIP Service-i | Svaki servis i zavisnost ima Service; adrese u ConfigMap-ama su DNS imena (`shortener.linkly.svc.cluster.local`), ne IP-ovi. | ⬜ |
| L-502 | DNS u klasteru | Iz debug poda (`nicolaka/netshoot` ili `busybox`): `nslookup` kratkog i punog imena, objašnjen `resolv.conf` (search domeni, `ndots`). | ⬜ |
| L-503 | Endpoints/EndpointSlice | Za Service pokazano koji pod IP-ovi su iza njega i kako se lista menja kad pod nije ready. | ⬜ |
| L-504 | Izbor ingress controller-a | Odluka Traefik vs Gateway API (Envoy Gateway) zapisana sa razlogom (ingress-nginx je penzionisan). | ⬜ |
| L-505 | Spoljni ulaz | `http://linkly.localhost/` → web, `/r/*` → shortener, sa host mašine, bez port-forward-a. | ⬜ |
| L-506 | Gateway API (ako nije izabran u L-504) | Isto rutiranje preko `Gateway` + `HTTPRoute`; poređenje sa Ingress-om u 3 rečenice. | ⬜ |
| L-507 | NetworkPolicy (opciono) | Samo shortener i worker smeju do Postgres-a; zahteva CNI koji ih sprovodi: proveri da li ih kindnet u tvojoj kind verziji sprovodi (novije verzije bi trebalo, nisam siguran), i dokaži testom da je saobraćaj stvarno blokiran. | ⬜ |

**Drill:** pogrešan selector u Service-u → prazni Endpoints → 503 na ingress-u; pogrešan `targetPort`; `headless` Service: šta vraća DNS.

---

## Ep 6: Deployment i rollout

**Preduslov:** Modul 6 (KIA pogl. 14, 15).

| ID | Tiket | DoD | Status |
|---|---|---|---|
| L-601 | Pod → Deployment | Svi stateless servisi (web, shortener, worker, Redis) kao Deployment; goli pod manifesti obrisani. | ⬜ |
| L-602 | Skaliranje | Shortener na 3 replike; pokazano da se zahtevi dele (ime poda u odgovoru ili logu). | ⬜ |
| L-603 | Rolling update | v2 shortener-a (vidljiva razlika, npr. header `X-Version`); rollout uz neprekidan `curl` u petlji: 0 grešaka. `maxSurge`/`maxUnavailable` obrazloženi. | ⬜ |
| L-604 | Rollback | Loš image → zaglavljen rollout → `kubectl rollout undo`; istorija revizija (`rollout history`). | ⬜ |
| L-605 | Više worker replika | 3 worker replike na istom durable consumer-u: event se obrađuje tačno jednom (ili zapisano zašto ne). | ⬜ |

**Drill:** obriši pod Deployment-a → ReplicaSet ga vraća (uporedi sa Epom 1); rollout bez readiness probe → greške tokom update-a; obriši ReplicaSet ručno.

---

## Ep 7: Stateful i batch workload-i

**Preduslov:** Modul 7 (KIA pogl. 16, 17, 18). Ep 8 (PVC) se može raditi pre ili uporedo.

| ID | Tiket | DoD | Status |
|---|---|---|---|
| L-701 | Postgres kao StatefulSet | Ručno pisan, headless Service, `volumeClaimTemplates`; pod ime `postgres-0` stabilno posle brisanja. | ⬜ |
| L-702 | NATS preko Helm-a | `helm install` zvaničnog NATS chart-a sa JetStream-om; `helm template` izlaz uporeden sa ručnim Postgres StatefulSet-om (šta chart dodaje). | ⬜ |
| L-703 | `stats-api` (Python/FastAPI) | Nov servis (Deployment + Service), web ga zove za grafikon. | ⬜ |
| L-704 | `report` CronJob | Jednom dnevno (za test: svaki minut) čita agregate i loguje izveštaj; `concurrencyPolicy`, `successfulJobsHistoryLimit` podešeni. | ⬜ |
| L-705 | Migracija kao Job | Šema baze se primenjuje Job-om umesto init kontejnera; zapisano šta je bolje i zašto. | ⬜ |
| L-706 | DaemonSet (opciono) | Mali log agent po node-u; pokazano da ga ima tačno jedan po node-u, uključujući kad dodaš node. | ⬜ |

**Drill:** obriši `postgres-0` → isto ime, isti PVC; Job koji pada → `backoffLimit`; CronJob koji traje duže od intervala.

---

## Ep 8: Trajni podaci

**Preduslov:** Modul 8 (KIA pogl. 10).

| ID | Tiket | DoD | Status |
|---|---|---|---|
| L-801 | PVC za Postgres i NATS | Podaci preživljavaju brisanje poda i StatefulSet-a (ali ne PVC-a); provereno. | ⬜ |
| L-802 | StorageClass na kind-u | Objašnjeno koji provisioner kind koristi, gde fizički leže podaci (na kom node kontejneru) i šta `reclaimPolicy` radi. | ⬜ |
| L-803 | Bez PVC-a | Isti Postgres sa `emptyDir` → brisanje poda briše podatke; uporedno zapisano. | ⬜ |

---

## Ep 9: Van knjige (posle modula 1–8)

| ID | Tiket | DoD | Status |
|---|---|---|---|
| L-901 | Kustomize | `deploy/base` + `overlays/dev`, `overlays/prod` (replike, resursi, tag); kopije iz L-303 obrisane. | ⬜ |
| L-902 | Sopstveni Helm chart | Chart za linkly servise; `values-dev.yaml` / `values-prod.yaml`; `helm upgrade` i `helm rollback` isprobani. | ⬜ |
| L-903 | HPA | metrics-server na kind-u; HPA za shortener po CPU; load test (`hey` ili `k6`) pokazuje skaliranje gore i dole. | ⬜ |
| L-904 | RBAC | ServiceAccount za worker sa minimalnim pravima; pokazano šta default SA sme, a šta ne (`kubectl auth can-i --as`). | ⬜ |
| L-905 | Observability (opciono) | Prometheus metrike iz bar jednog servisa, kube-prometheus-stack chart, jedan Grafana dashboard. | ⬜ |
| L-906 | Lokalni dev loop (opciono) | Tilt ili Skaffold: izmena koda → novi pod bez ručnog build/load/apply. | ⬜ |

---

## Ep 10: TLS i mTLS

**Cilj:** razumeti lanac poverenja (CA → sertifikat → SAN → verifikacija) i mTLS, prvo na PKI-ju samog klastera, pa ručno na svojim servisima, pa automatizovano (cert-manager, service mesh). Ovo je realna produkciona potreba, ne opciono.
**Preduslov:** L-1001 posle modula 1; L-1002…1006 posle Epa 5 (Service DNS imena = SAN); L-1007…1009 posle Epa 9 (Helm).

| ID | Tiket | DoD | Status |
|---|---|---|---|
| L-1001 | Anatomija PKI-ja klastera | Za kubeconfig klijentski sertifikat, `apiserver.crt` i `apiserver-kubelet-client.crt` (u kind node-u, `/etc/kubernetes/pki`): subject, issuer, SAN, rok; ko kome dokazuje identitet; nacrtan lanac poverenja. Objašnjeno kako CN/O iz kubeconfig sertifikata postaju korisnik/grupa za RBAC. | ⬜ |
| L-1002 | Sopstveni CA ručno | Root CA + server sertifikat za shortener sa SAN = DNS ime Service-a (kratko i puno ime), `openssl` (ili `step`/`cfssl`); objašnjeno zašto CN nije dovoljan i šta je SAN. Ključevi van git-a. | ⬜ |
| L-1003 | TLS na ingress-u | `https://linkly.localhost` sa sertifikatom iz L-1002 u Secret-u tipa `kubernetes.io/tls`; browser/`curl` veruje tek uz uvezen CA (`--cacert`). | ⬜ |
| L-1004 | Servis-servis TLS ručno | web → shortener preko HTTPS-a; klijent ima CA (ConfigMap) i proverava server sertifikat. Zapisane tačne poruke greške za: pogrešan SAN, istekao sertifikat, nepoznat CA. | ⬜ |
| L-1005 | mTLS ručno | Shortener traži klijentski sertifikat; samo web i stats-api imaju sertifikat potpisan CA-om; `curl` bez njega pada na handshake-u. Konfiguracija u sva tri jezika (Go `tls.Config`, Node `https`/`tls`, Python `ssl`). | ⬜ |
| L-1006 | TLS prema zavisnostima | Postgres sa `sslmode=verify-full`; NATS sa TLS-om (i opciono klijentskim sertifikatima). | ⬜ |
| L-1007 | cert-manager | Ručni CA zamenjen cert-manager-om (CA `Issuer`), sertifikati kao `Certificate` objekti sa automatskom obnovom. Drill: kratak rok → posmatraj rotaciju; ko primeti novi sertifikat (env ne, mount da, proces možda tek posle reload-a). | ⬜ |
| L-1008 | Service mesh mTLS | Linkerd (ili Istio ambient) uključi mTLS između pod-ova bez izmene koda; poređenje sa L-1005: šta je mesh preuzeo, gde živi sertifikat (sidecar / node proxy), šta aplikacija više ne vidi, kako se proverava da je saobraćaj zaista šifrovan. | ⬜ |
| L-1009 | Rotacija i istek | Šta se desi kad istekne leaf, a šta kad istekne CA; rotacija CA bez prekida (bundle starog i novog CA). | ⬜ |

**Drill:** pogrešan SAN; istekao sertifikat; klijent bez CA; server šalje leaf bez intermediate-a; mTLS klijent bez sertifikata; sertifikat rotiran, a proces drži stari u memoriji.
**Pitanje epa:** ko u svakoj vezi dokazuje identitet kome, čime (koji sertifikat, koji CA) i gde to vidim (`openssl s_client`, logovi, k9s)?

---

## Zatvaranje

Kad su epovi 0–8 i 10 gotovi: `retro.md` u vault-u (`projects/linkly/`), mehanizmi iz drill-ova u `Kubernetes/_Pitfalls - Kubernetes.md`, recap prebačen u Done.
