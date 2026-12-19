# Drills: break it → fix it

One entry per drill. The goal is pattern recognition: which symptom in `k9s` / `kubectl` points to which mechanism.

## Template

```
### <phase> — <short name>
**Broke:** what exactly I changed.
**Symptom:** what is visible (pod status, events, logs, HTTP response).
**Mechanism:** why (who in the chain API server → controller → kubelet → runtime reacted, and how).
**Proof:** command + relevant output.
**Fix:** what restored the state.
```

## Planned drills

- Phase 1: wrong image tag → `ImagePullBackOff`; `kubectl delete pod` on a bare Pod (nothing brings it back).
- Phase 2: failing readiness probe → `Running` but 0/1 READY; memory limit too low → `OOMKilled` / `CrashLoopBackOff`.
- Phase 3: a selector that matches no labels.
- Phase 4: deleted Secret → `CreateContainerConfigError`; ConfigMap change: env vs mount (who sees the change).
- Phase 5: wrong selector in a Service → empty Endpoints → 503; wrong port / targetPort.
- Phase 6: rollout with a bad image → stuck rollout, `kubectl rollout undo`; `kubectl delete pod` on a Deployment (it comes back).
- Phase 7–8: deleting the Postgres pod with and without a PVC.
- Phase 10: wrong SAN, expired certificate, unknown CA, missing intermediate, mTLS client without a certificate, rotated certificate the process doesn't pick up.

## Entries

_(none yet)_
