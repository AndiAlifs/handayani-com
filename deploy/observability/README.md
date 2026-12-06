# Handayani Observability Stack (Kubernetes)

Self-hosted observability for YPA Handayani across two namespaces (`observability` and `langfuse`):

- **Public Grafana (`grafana.<domain>`):** Anonymous Viewer, login & Explore disabled, Prometheus only. Shows PII-free AI agent, platform, and WhatsApp pipeline metrics for `handayani` (prod) and `handayani-staging`.
- **Owner Grafana (`ops.<domain>`):** Login required. Prometheus, Loki (service logs), Tempo (content-free request traces), and read-only PostgreSQL access to both environments for business dashboards.
- **Self-hosted Langfuse (`langfuse.<domain>`):** Owner-only login (sign-up disabled). Full prompts, replies, citations, latency, and token usage recorded through an isolated OpenTelemetry `TracerProvider`.

## Pinned Helm Chart Versions

| Release | Repository | Chart | Version |
|---|---|---|---|
| `kube-prometheus-stack` | `prometheus-community` | `kube-prometheus-stack` | `94.3.0` |
| `grafana-public` | `grafana` | `grafana` | `10.5.15` |
| `loki` | `grafana` | `loki` | `6.55.0` |
| `tempo` | `grafana` | `tempo` | `1.24.4` |
| `alloy` | `grafana` | `alloy` | `1.16.0` |
| `langfuse` | `langfuse` | `langfuse` | `2.3.1` |

## Memory Budget (<= 5 GB Target)

ClickHouse runs as a standalone single-pod `StatefulSet` (`langfuse-clickhouse.yaml`) with an XML memory cap (`~900 MiB`) and disabled internal `*_log` system tables (`clickhouse.deploy: false` in `values/langfuse.yaml`).

| Component | Namespace | Memory Request | Memory Limit | Storage |
|---|---|---|---|---|
| Prometheus | `observability` | 512 Mi | 1024 Mi | 20 Gi (15d) |
| Prometheus Operator + Alertmanager + KSM + Node Exporter | `observability` | 184 Mi | 512 Mi | — |
| Owner Grafana | `observability` | 160 Mi | 384 Mi | — |
| Public Grafana | `observability` | 128 Mi | 256 Mi | — |
| Loki (SingleBinary + gateway) | `observability` | 224 Mi | 448 Mi | 10 Gi (7d) |
| Tempo (monolithic) | `observability` | 192 Mi | 384 Mi | 10 Gi (3d) |
| Grafana Alloy (per node) | `observability` | 128 Mi | 256 Mi | — |
| Langfuse Postgres (CNPG) | `langfuse` | 256 Mi | 512 Mi | 10 Gi |
| Langfuse ClickHouse (low-mem XML) | `langfuse` | 512 Mi | 1280 Mi | 50 Gi |
| Langfuse Web + Worker | `langfuse` | 768 Mi | 1536 Mi | — |
| Langfuse Redis (Valkey) + S3 (SeaweedFS) | `langfuse` | 192 Mi | 512 Mi | 2 Gi + 20 Gi |
| **Total Requests (1-node baseline)** | | **~3.25 Gi** | | **122 Gi** |

## 1. Prerequisites & Domain Edits

Cluster prerequisites from [`deploy/k8s/README.md`](../k8s/README.md): CloudNativePG, `ingress-nginx`, `cert-manager` (`ClusterIssuer: letsencrypt`), and a CNI enforcing `NetworkPolicy`.

For platform metrics outside these charts:
- Enable `ingress-nginx` metrics and ServiceMonitor (`controller.metrics.enabled=true`, `controller.metrics.serviceMonitor.enabled=true`).
- Enable CNPG operator metrics (`monitoring.podMonitorEnabled=true`).

Before installing, replace `handayani.example.com` with your real domain in:
- `values/kube-prometheus-stack.yaml` (`ops.<domain>`)
- `values/grafana-public.yaml` (`grafana.<domain>`)
- `values/langfuse.yaml` (`langfuse.<domain>`)

## 2. Create Required Secrets

Create the namespaces first (`kubectl apply -f deploy/observability/namespaces.yaml`), then create the secrets (never commit them):

```bash
# Owner Grafana admin login
kubectl -n observability create secret generic grafana-owner-admin \
  --from-literal=admin-user=owner \
  --from-literal=admin-password="$(openssl rand -base64 24)"

# Read-only Postgres passwords for Owner Grafana's Business dashboard
kubectl -n observability create secret generic grafana-postgres-credentials \
  --from-literal=PG_RO_PASSWORD_PROD='choose-strong-prod-ro-pw' \
  --from-literal=PG_RO_PASSWORD_STAGING='choose-strong-staging-ro-pw'

# Langfuse v3 core secrets
kubectl -n langfuse create secret generic langfuse-app-secrets \
  --from-literal=nextauth-secret="$(openssl rand -base64 32)" \
  --from-literal=salt="$(openssl rand -hex 32)" \
  --from-literal=encryption-key="$(openssl rand -hex 32)"

# Langfuse backing store credentials
kubectl -n langfuse create secret generic langfuse-clickhouse-auth \
  --from-literal=password="$(openssl rand -hex 24)"

kubectl -n langfuse create secret generic langfuse-redis-auth \
  --from-literal=password="$(openssl rand -hex 24)"

kubectl -n langfuse create secret generic langfuse-s3-auth \
  --from-literal=root-user=langfuse \
  --from-literal=root-password="$(openssl rand -hex 24)"

# Headless Langfuse org/project/owner bootstrap (prod project keys)
PROD_PK="pk-lf-$(openssl rand -hex 16)"
PROD_SK="sk-lf-$(openssl rand -hex 16)"
kubectl -n langfuse create secret generic langfuse-init \
  --from-literal=LANGFUSE_INIT_ORG_ID=handayani \
  --from-literal=LANGFUSE_INIT_ORG_NAME="YPA Handayani" \
  --from-literal=LANGFUSE_INIT_PROJECT_ID=prod \
  --from-literal=LANGFUSE_INIT_PROJECT_NAME=prod \
  --from-literal=LANGFUSE_INIT_PROJECT_PUBLIC_KEY="$PROD_PK" \
  --from-literal=LANGFUSE_INIT_PROJECT_SECRET_KEY="$PROD_SK" \
  --from-literal=LANGFUSE_INIT_USER_EMAIL=owner@handayani.example.com \
  --from-literal=LANGFUSE_INIT_USER_NAME="Owner" \
  --from-literal=LANGFUSE_INIT_USER_PASSWORD="$(openssl rand -base64 24)"

# Wire Langfuse prod keys into the `handayani` namespace (and add CHAT_ID_SALT to handayani-secrets)
kubectl -n handayani create secret generic handayani-langfuse \
  --from-literal=LANGFUSE_PUBLIC_KEY="$PROD_PK" \
  --from-literal=LANGFUSE_SECRET_KEY="$PROD_SK"
```

### Read-Only PostgreSQL User (Run in `handayani` and `handayani-staging`)

```sql
CREATE ROLE grafana_ro LOGIN PASSWORD 'choose-strong-ro-pw';
GRANT CONNECT ON DATABASE handayani TO grafana_ro;
GRANT USAGE ON SCHEMA public TO grafana_ro;
GRANT SELECT ON ALL TABLES IN SCHEMA public TO grafana_ro;
-- Tables the gateway creates later (AutoMigrate, new migrations) are owned by
-- the app role, so the default privilege must be set FOR that role; without
-- FOR ROLE it only covers tables created by whoever runs this script.
ALTER DEFAULT PRIVILEGES FOR ROLE handayani IN SCHEMA public GRANT SELECT ON TABLES TO grafana_ro;
```

Run it as a superuser (`kubectl -n handayani exec -it postgres-1 -- psql handayani`), which may
set default privileges for another role. `handayani` is the CNPG app owner in both namespaces.

## 3. Install Order

1. Install observability **first** (it installs the `ServiceMonitor`, `PodMonitor`, and `PrometheusRule` CRDs):
   ```bash
   ./deploy/observability/install.sh
   ```
2. Apply (or re-apply) the app overlays so `core`/`ai` pick up metrics port `9091`, OTLP/Langfuse env, `ServiceMonitor`s, and the updated `NetworkPolicy` rules:
   ```bash
   kubectl apply -k deploy/k8s/overlays/prod
   kubectl apply -k deploy/k8s/overlays/staging
   ```
3. **Staging Langfuse project:** Log in to `https://langfuse.<domain>`, create a second project named `staging` under org `YPA Handayani`, generate an API key pair, and create `handayani-langfuse` in namespace `handayani-staging`.

## 4. Data Retention & Privacy (UU PDP)

> **Customer conversations in Langfuse are kept indefinitely until manually deleted.** Automatic retention in self-hosted Langfuse is an Enterprise-only feature. Volume alerts fire at **75%** (warning) and **90%** (critical) on ClickHouse (50 Gi) and S3 (20 Gi) PVCs.

- **Delete one customer's traces:** In Langfuse UI → **Sessions**, locate the salted `session_id` (or search traces), select the traces, and click **Delete** — or use the Langfuse Public API (`DELETE /api/public/traces/<traceId>` with Basic auth `pk:sk`).
- **Delete an entire project (e.g. wipe staging):** Langfuse UI → **Project Settings → General → Delete Project**.

## 5. Alert Contact Points

Alert rules in `rules/handayani.rules.yaml` evaluate continuously and route to Alertmanager's `null` receiver by default. To receive Telegram, Slack, email, or webhook alerts, add a receiver in `values/kube-prometheus-stack.yaml` under `alertmanager.config.receivers` and point `alertmanager.config.route.receiver` to it, then re-run `install.sh`.
