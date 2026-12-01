# Deploying YPA Handayani on Kubernetes

Kustomize manifests for one namespace per environment:

```
deploy/k8s/
├── base/                 everything an environment needs
│   ├── config.yaml       ConfigMap handayani-config (non-secret settings)
│   ├── postgres.yaml     CloudNativePG Cluster "postgres"
│   ├── core.yaml         Go gateway: Deployment (+ migrate init container), Service, uploads PVC
│   ├── ai.yaml           FastAPI AI service: Deployment, Service (internal only)
│   ├── web.yaml          Angular SPA on unprivileged nginx: Deployment, Service
│   ├── waha.yaml         WhatsApp HTTP API: StatefulSet (exactly 1), Service
│   ├── ingress.yaml      one HTTPS host: /api → core, / → web
│   └── networkpolicies.yaml
└── overlays/
    ├── staging/          namespace handayani-staging, demo data, 1 DB instance
    └── prod/             namespace handayani, no demo data, 2 DB instances, backups
```

## 1. Cluster prerequisites (once per cluster)

| What | Why | Install |
|---|---|---|
| CloudNativePG operator (`cnpg-system`) | runs the `postgres` Cluster | <https://cloudnative-pg.io/documentation/current/installation_upgrade/> |
| Barman Cloud plugin for CNPG | prod backups (`overlays/prod/backup.yaml`) | <https://cloudnative-pg.io/plugin-barman-cloud/> (needs cert-manager) |
| ingress-nginx (`ingress-nginx`) | the Ingress (`ingressClassName: nginx`) | <https://kubernetes.github.io/ingress-nginx/deploy/> |
| cert-manager + a ClusterIssuer named `letsencrypt` | the TLS certificate | <https://cert-manager.io/docs/installation/> |
| A CNI that enforces NetworkPolicy | the policies in `networkpolicies.yaml` | most managed clusters; Calico/Cilium otherwise |

The NetworkPolicies identify the ingress controller and the CNPG operator by
their namespaces, `ingress-nginx` and `cnpg-system`. Adjust
`networkpolicies.yaml` if yours differ.

## 2. Per environment

Edit the overlay first:

- the hostname, in both the ConfigMap patch (`PUBLIC_BASE_URL`) and the Ingress patch;
- `TRUSTED_PROXIES` (base `config.yaml`, default `10.0.0.0/8`): narrow it to
  your cluster's pod CIDR, so only the ingress controller's X-Forwarded-For is
  trusted by the rate limiter;
- prod only: the bucket in `overlays/prod/backup.yaml`.

Create the namespace's secrets. They are deliberately not in Git:

```bash
NS=handayani   # or handayani-staging

kubectl create namespace $NS

kubectl -n $NS create secret generic handayani-secrets \
  --from-literal=JWT_SECRET="$(openssl rand -base64 48)" \
  --from-literal=SEED_ADMIN_PASSWORD='choose-a-strong-one' \
  --from-literal=WAHA_API_KEY="$(openssl rand -hex 24)" \
  --from-literal=WAHA_HMAC_KEY="$(openssl rand -hex 32)" \
  --from-literal=WAHA_DASHBOARD_USERNAME=admin \
  --from-literal=WAHA_DASHBOARD_PASSWORD="$(openssl rand -base64 18)" \
  --from-literal=AI_API_KEY='' \
  --from-literal=CHAT_ID_SALT="$(openssl rand -hex 32)" \
  --from-literal=RAG_SERVICE_USERNAME='' \
  --from-literal=RAG_SERVICE_PASSWORD=''

# prod only: credentials for the backup bucket
kubectl -n $NS create secret generic backup-credentials \
  --from-literal=ACCESS_KEY_ID=... --from-literal=ACCESS_SECRET_KEY=...
```

- `SEED_ADMIN_PASSWORD` is the password of the super admin `admin`, created on
  the first start. Change it on the dashboard afterwards; the key can then be removed.
- `AI_API_KEY` empty means offline fallbacks (managers can also configure a
  provider on Notifikasi → Asisten AI). `RAG_SERVICE_*` (a manager account)
  adds the instructor section to the RAG document.

If the images are private on GHCR, add an image pull secret and reference it
from the three Deployments (`imagePullSecrets`).

## 3. Deploy

Install the observability stack **first** if you are using [`deploy/observability/`](../observability/README.md), because `base/monitoring.yaml` defines `ServiceMonitor` and `PodMonitor` resources whose CRDs come from `kube-prometheus-stack`.

```bash
kubectl apply -k deploy/k8s/overlays/prod
kubectl -n handayani get pods -w
```

What happens:

1. CNPG creates the `postgres` cluster and the `postgres-app` Secret (the apps
   read its `uri` key as `DATABASE_URL`).
2. Each `core` pod's `migrate` init container runs `server migrate`. Under a
   Postgres advisory lock it migrates the schema and seeds empty tables, then
   exits. The gateway container starts with `RUN_MIGRATIONS=false`.
3. The gateway pod holding the worker lock runs the WhatsApp sender and the
   notification dispatcher. Any other gateway pod serves requests only.

Then pair WhatsApp: log in as `admin` and open **/dashboard/whatsapp**.

## Releases

CI (`.github/workflows/images.yml`) pushes each commit on `main` as
`ghcr.io/andialifs/handayani-com/{core,ai,web}:sha-<short sha>` and `:main`.
Pin a release by setting all three images in the overlay to the same SHA:

```bash
cd deploy/k8s/overlays/prod
for s in core ai web; do
  kustomize edit set image handayani-$s=ghcr.io/andialifs/handayani-com/$s:sha-abc1234
done
kubectl apply -k .
```

`core` uses `strategy: Recreate`, so a release has a few seconds without the
API. Its uploads volume is ReadWriteOnce: only one node can mount it.

## Scaling

| Component | Replicas | Limit |
|---|---|---|
| web, ai | any | stateless |
| core | 1 | uploads on a ReadWriteOnce volume; per-process rate limiter and live WhatsApp events. Move uploads to object storage (or RWX storage) and switch to RollingUpdate before raising it. The background workers are already single-runner. |
| waha | **exactly 1** | one paired phone = one WhatsApp Web session |
| postgres | 1 (staging) / 2 (prod) | CNPG fails over to the replica automatically |

## Backups and restore

- **Database:** prod archives WAL continuously and takes a base backup nightly
  at 02:00 WITA, kept 30 days, so it can be restored to any point in that
  window. Practise a restore into a scratch namespace before you need one
  (CNPG `bootstrap.recovery`).
- **Not covered:** `core-uploads` (pre-read files; the `material_files` rows
  point into it) and `sessions-waha-0` (the WhatsApp pairing). Snapshot both
  with your storage provider's tooling.

## Useful commands

```bash
kubectl -n handayani logs deploy/core -c migrate        # what the last migration did
kubectl -n handayani logs deploy/core | grep Workers    # which pod runs the workers
kubectl -n handayani port-forward svc/waha 3000:3000    # WAHA's own dashboard
kubectl -n handayani exec -it postgres-1 -- psql handayani
kubectl cnpg status postgres -n handayani               # with the cnpg kubectl plugin
```
