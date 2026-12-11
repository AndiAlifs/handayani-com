# Kubernetes Deployment Guide (K3s — Staging & Production)

Plain Kubernetes YAML manifests for deploying **YPA Handayani (`handayani-com`)** into two isolated namespaces on your self-hosted K3s VPS (`43.156.154.65`), using the same workflow as `absence_alip`.

> Note: This `k8s/` folder targets your single-node K3s VPS (Traefik + `cert-manager` + plain PostgreSQL `StatefulSet`, no operators required). The existing [`deploy/k8s/`](../deploy/k8s/README.md) Kustomize + CloudNativePG manifests remain untouched for operator-managed clusters and CI.

| Environment | Directory | Namespace | Images | Replicas (`core`/`ai`/`web`/`waha`) | PVCs (`pg`/`uploads`/`waha`) | `SEED_DEMO` | URL |
|---|---|---|---|---|---|---|---|
| **Staging** | `k8s/staging/` | `handayani-staging` | `andyalyf/handayani-*:latest` | `1` / `1` / `1` / `0` *(toggleable)* | `5Gi` / `2Gi` / `1Gi` | `true` | `http://staging-handayani.43.156.154.65.nip.io` |
| **Prod** | `k8s/prod/` | `handayani-prod` | `andyalyf/handayani-*:v1.0.0` | `1` / `1` / `1` / `1` | `10Gi` / `5Gi` / `1Gi` | `false` | `https://handayani.aleep.my.id` |

---

## 0. Prerequisites (One-Time)

1. **DNS (`prod`):** Add an `A` record in Hostinger for **`handayani.aleep.my.id` → `43.156.154.65`**.
2. **Cluster & Firewall:** On `VM-0-6-ubuntu`, `cert-manager`, `ClusterIssuer/letsencrypt-prod`, Traefik, TCP `80`/`443` in Tencent Cloud Lighthouse Firewall, and the Ubuntu 26.04 AppArmor `sysctl` fix are already configured. (On a brand-new cluster, install `cert-manager` and apply a copy of `k8s/cluster-issuer.example.yaml`.)
3. **Build & Push Docker Images** from your dev machine (`c:\projects\handayani-com`):

```bash
docker build -t andyalyf/handayani-core:v1.0.0 -t andyalyf/handayani-core:latest ./core
docker build -t andyalyf/handayani-ai:v1.0.0   -t andyalyf/handayani-ai:latest   ./backend
docker build -t andyalyf/handayani-web:v1.0.0  -t andyalyf/handayani-web:latest  ./frontend

docker push andyalyf/handayani-core:v1.0.0 && docker push andyalyf/handayani-core:latest
docker push andyalyf/handayani-ai:v1.0.0   && docker push andyalyf/handayani-ai:latest
docker push andyalyf/handayani-web:v1.0.0  && docker push andyalyf/handayani-web:latest
```

---

## 1. Copy Manifests to Your K3s VPS

From Git Bash on Windows:

```bash
scp -r c:/projects/handayani-com/k8s ubuntu@43.156.154.65:~/handayani-k8s
```

---

## 2. Deploy Staging First (`handayani-staging`)

Run on your K3s VPS (`ubuntu@43.156.154.65`):

```bash
cd ~/handayani-k8s/staging

sudo kubectl apply -f 00-namespace.yaml
sudo kubectl apply -f 01-configmap.yaml

# Create staging secret (never commit real secrets)
sudo kubectl -n handayani-staging create secret generic handayani-secret \
  --from-literal=DB_USER=handayani_staging \
  --from-literal=DB_PASSWORD="$(openssl rand -base64 24)" \
  --from-literal=JWT_SECRET="$(openssl rand -hex 32)" \
  --from-literal=SEED_ADMIN_PASSWORD="" \
  --from-literal=WAHA_API_KEY="$(openssl rand -hex 24)" \
  --from-literal=WAHA_HMAC_KEY="$(openssl rand -hex 32)" \
  --from-literal=WAHA_DASHBOARD_USERNAME=admin \
  --from-literal=WAHA_DASHBOARD_PASSWORD="$(openssl rand -base64 18)" \
  --from-literal=AI_API_KEY="" \
  --from-literal=CHAT_ID_SALT="$(openssl rand -hex 32)" \
  --from-literal=RAG_SERVICE_USERNAME="" \
  --from-literal=RAG_SERVICE_PASSWORD=""

sudo kubectl apply -f 03-postgres.yaml
sudo kubectl apply -f 04-core.yaml
sudo kubectl apply -f 05-ai.yaml
sudo kubectl apply -f 06-waha.yaml
sudo kubectl apply -f 07-web.yaml
sudo kubectl apply -f 08-ingress.yaml
```

Verify staging rollout:

```bash
sudo kubectl -n handayani-staging rollout status statefulset/postgres
sudo kubectl -n handayani-staging rollout status deployment/core
sudo kubectl -n handayani-staging rollout status deployment/ai
sudo kubectl -n handayani-staging rollout status deployment/web
sudo kubectl -n handayani-staging get pods,svc,ingress

# Smoke test staging Ingress from the VPS
curl -i -H "Host: staging-handayani.43.156.154.65.nip.io" http://127.0.0.1/api/health
```

Open **`http://staging-handayani.43.156.154.65.nip.io`** in your browser (`SEED_DEMO=true` seeds the demo dataset automatically).

### Optional: Enable WAHA on Staging
WAHA defaults to `replicas: 0` on staging to save ~512Mi–1.5Gi VPS RAM (`core` degrades gracefully). Toggle it on whenever you need to test WhatsApp in staging:

```bash
sudo kubectl -n handayani-staging scale statefulset/waha --replicas=1
# Turn off again when done:
sudo kubectl -n handayani-staging scale statefulset/waha --replicas=0
```

---

## 3. Deploy Production (`handayani-prod`)

Once DNS (`handayani.aleep.my.id → 43.156.154.65`) resolves and staging is verified:

```bash
cd ~/handayani-k8s/prod

sudo kubectl apply -f 00-namespace.yaml
sudo kubectl apply -f 01-configmap.yaml

# Create independent production secret (replace CHOOSE_A_STRONG_ADMIN_PASSWORD!)
sudo kubectl -n handayani-prod create secret generic handayani-secret \
  --from-literal=DB_USER=handayani_prod \
  --from-literal=DB_PASSWORD="$(openssl rand -base64 24)" \
  --from-literal=JWT_SECRET="$(openssl rand -hex 32)" \
  --from-literal=SEED_ADMIN_PASSWORD="CHOOSE_A_STRONG_ADMIN_PASSWORD" \
  --from-literal=WAHA_API_KEY="$(openssl rand -hex 24)" \
  --from-literal=WAHA_HMAC_KEY="$(openssl rand -hex 32)" \
  --from-literal=WAHA_DASHBOARD_USERNAME=admin \
  --from-literal=WAHA_DASHBOARD_PASSWORD="$(openssl rand -base64 18)" \
  --from-literal=AI_API_KEY="" \
  --from-literal=CHAT_ID_SALT="$(openssl rand -hex 32)" \
  --from-literal=RAG_SERVICE_USERNAME="" \
  --from-literal=RAG_SERVICE_PASSWORD=""

sudo kubectl apply -f 03-postgres.yaml
sudo kubectl apply -f 04-core.yaml
sudo kubectl apply -f 05-ai.yaml
sudo kubectl apply -f 06-waha.yaml
sudo kubectl apply -f 07-web.yaml
sudo kubectl apply -f 08-ingress.yaml
```

Verify prod rollout and TLS certificate:

```bash
sudo kubectl -n handayani-prod rollout status statefulset/postgres
sudo kubectl -n handayani-prod rollout status deployment/core
sudo kubectl -n handayani-prod rollout status deployment/ai
sudo kubectl -n handayani-prod rollout status statefulset/waha
sudo kubectl -n handayani-prod rollout status deployment/web
sudo kubectl -n handayani-prod get pods,svc,certificate,ingress

# Smoke test prod Ingress
curl -i https://handayani.aleep.my.id/api/health
```

Then:
1. Log in at **`https://handayani.aleep.my.id`** as `admin` using `SEED_ADMIN_PASSWORD`, and change the password immediately.
2. Pair WhatsApp at **`/dashboard/whatsapp`**.
3. Configure an AI provider API key either in **Notifikasi → Asisten AI** or by setting `AI_API_KEY` in `handayani-secret`.

---

## 4. Release & Promotion Workflow (Staging → Prod)

```bash
# 1. Build & push new release tags from your dev machine
TAG=v1.1.0
docker build -t andyalyf/handayani-core:$TAG -t andyalyf/handayani-core:latest ./core
docker build -t andyalyf/handayani-ai:$TAG   -t andyalyf/handayani-ai:latest   ./backend
docker build -t andyalyf/handayani-web:$TAG  -t andyalyf/handayani-web:latest  ./frontend

docker push andyalyf/handayani-core:$TAG && docker push andyalyf/handayani-core:latest
docker push andyalyf/handayani-ai:$TAG   && docker push andyalyf/handayani-ai:latest
docker push andyalyf/handayani-web:$TAG  && docker push andyalyf/handayani-web:latest

# 2. Roll out to staging first (pulls :latest)
sudo kubectl -n handayani-staging rollout restart deployment/core deployment/ai deployment/web

# 3. After verifying staging, promote pinned tag to prod
# Note: update BOTH the migrate initContainer and core container images!
sudo kubectl -n handayani-prod set image deployment/core migrate=andyalyf/handayani-core:$TAG core=andyalyf/handayani-core:$TAG
sudo kubectl -n handayani-prod set image deployment/ai   ai=andyalyf/handayani-ai:$TAG
sudo kubectl -n handayani-prod set image deployment/web  web=andyalyf/handayani-web:$TAG
```

> Note: `core` uses `strategy: Recreate` (because `core-uploads` is a `ReadWriteOnce` PVC), so a `core` rollout has a brief ~5–10s API reconnect window while the old pod detaches the volume and `migrate` runs on the new pod.

---

## 5. Useful Operations & VPS Capacity Control

```bash
# Logs
sudo kubectl -n handayani-prod logs deploy/core -c migrate
sudo kubectl -n handayani-prod logs -l app.kubernetes.io/name=core -f
sudo kubectl -n handayani-prod logs -l app.kubernetes.io/name=ai -f
sudo kubectl -n handayani-prod logs statefulset/waha -f

# Reach WAHA's own dashboard locally via port-forward
sudo kubectl -n handayani-prod port-forward svc/waha 3000:3000

# Pause staging completely (frees all staging RAM/CPU while keeping PVCs intact)
sudo kubectl -n handayani-staging scale deployment/core deployment/ai deployment/web statefulset/postgres statefulset/waha --replicas=0

# Resume staging (leaves WAHA at 0)
sudo kubectl -n handayani-staging scale statefulset/postgres deployment/core deployment/ai deployment/web --replicas=1

# PostgreSQL backup (prod)
sudo kubectl -n handayani-prod exec statefulset/postgres -- \
  sh -c 'pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB"' > handayani-prod-backup.sql
```

> **Backups reminder:** `pg_dump` backs up the database. Also periodically back up the `core-uploads` PVC (uploaded pre-read material files referenced by `material_files`) and note that losing the `sessions-waha-0` PVC only requires re-scanning the WhatsApp QR code on `/dashboard/whatsapp`.

---

## 6. Automated CI/CD (GitHub Actions)

Workflows in [`.github/workflows/`](../.github/workflows/) mirror `absence_alip` with zero extra RAM overhead on the VPS:

| Workflow | Trigger | What it does |
|---|---|---|
| [`ci.yml`](../.github/workflows/ci.yml) | PRs & called by deploy workflows | Parallel gates: Go `vet`/`test`/`build` (`core`), Python `pytest` (`backend`), Angular prod build (`frontend`), `kubeconform -strict` (`k8s/`). |
| [`deploy-staging.yml`](../.github/workflows/deploy-staging.yml) | `main` push touching `core/`, `backend/`, `frontend/`, `k8s/staging/` (or manual) | Runs CI → builds & pushes `:sha-<7>` & `:latest` to Docker Hub → updates `handayani-staging` (`core` `migrate`+`core`, `ai`, `web`). Respects paused `replicas=0` unless `wake_if_paused=true` (and leaves `waha` untouched). |
| [`deploy-prod.yml`](../.github/workflows/deploy-prod.yml) | SemVer tags (`v*`, e.g. `v1.0.1`) or manual | Runs CI → builds & pushes pinned `vX.Y.Z` + `:latest` → updates `handayani-prod` → HTTPS smoke test on `https://handayani.aleep.my.id/api/health` → **auto-rolls back** on failure. |
| [`rollback.yml`](../.github/workflows/rollback.yml) | Manual (`workflow_dispatch`) | 1-click rollback for `prod` or `staging` to previous revision (`rollout undo`) or a specific tag. |

### Required GitHub **Repository Secrets**
Add these under **Settings → Secrets and variables → Actions → Repository secrets** *(not Environment secrets, so `build-and-push` and `rollback.yml` can read them)*. You can reuse the exact same values as `absence_alip`:

| Secret | Value |
|---|---|
| `DOCKERHUB_USERNAME` | `andyalyf` |
| `DOCKERHUB_TOKEN` | Docker Hub Personal Access Token (Read & Write) |
| `VPS_HOST` | `43.156.154.65` |
| `VPS_USER` | `root` (or `ubuntu` with passwordless `sudo kubectl`) |
| `VPS_SSH_KEY` | Private SSH deploy key (reuses `~/.ssh/nyampe_deploy`) |

### Release to Production via Git Tag
```bash
git tag v1.0.1
git push origin v1.0.1
```

---

## 7. VPS & K3s Notes

- **Non-root PostgreSQL (`70:70`):** `03-postgres.yaml` runs `postgres:16.6-alpine` directly as UID/GID `70` (`fsGroup: 70`) with `PGDATA=/var/lib/postgresql/data/pgdata`, skipping `su-exec`/`gosu` UID-switching stalls and `lost+found` init errors.
- **Stuck StatefulSet pod / partial PVC:** If `postgres-0` is ever interrupted mid-initialization, delete both the StatefulSet and its PVC before re-applying:
  ```bash
  sudo kubectl -n <namespace> delete statefulset postgres --ignore-not-found
  sudo kubectl -n <namespace> delete pvc postgres-data-postgres-0 --ignore-not-found
  sudo kubectl apply -f 03-postgres.yaml
  ```
- **Traefik & SSE:** Traefik streams `/api/admin/whatsapp/events` (Server-Sent Events) without response buffering and imposes no default 1 MB upload body cap.
