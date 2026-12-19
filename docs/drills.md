# Drills: pokvari → popravi

Jedan unos po drill-u. Cilj je prepoznavanje obrasca: koji simptom u `k9s`/`kubectl` vodi do kog mehanizma.

## Šablon

```
### <faza> — <kratak naziv>
**Pokvario:** šta sam tačno promenio.
**Simptom:** šta se vidi (status pod-a, events, logs, HTTP odgovor).
**Mehanizam:** zašto (ko u lancu API server → kontroler → kubelet → runtime je reagovao i kako).
**Potvrda:** komanda + relevantan izlaz.
**Popravka:** šta je vratilo stanje.
```

## Planirani drill-ovi

- Faza 1: pogrešan image tag → `ImagePullBackOff`; `kubectl delete pod` na golom Pod-u (niko ga ne vraća).
- Faza 2: readiness proba pada → `Running` ali 0/1 READY; premali memory limit → `OOMKilled` / `CrashLoopBackOff`.
- Faza 3: selector koji ne pogađa nijednu labelu.
- Faza 4: obrisan Secret → `CreateContainerConfigError`; izmena ConfigMap-e: env vs mount (ko vidi promenu).
- Faza 5: pogrešan selector u Service-u → prazni Endpoints → 503; pogrešan port/targetPort.
- Faza 6: rollout sa lošim image-om → zaglavljen rollout, `kubectl rollout undo`; `kubectl delete pod` na Deployment-u (vraća se).
- Faza 7–8: brisanje Postgres pod-a sa i bez PVC-a.
- Ep 10: pogrešan SAN, istekao sertifikat, nepoznat CA, nedostaje intermediate, mTLS klijent bez sertifikata, rotiran sertifikat koji proces ne vidi.

## Unosi

_(još nema)_
