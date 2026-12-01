#!/usr/bin/env bash
set -euo pipefail

# Installs the Handayani observability stack into `observability` and `langfuse`.
# Prerequisites: CloudNativePG operator, ingress-nginx, cert-manager, and the
# secrets listed in deploy/observability/README.md.

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

KUBE_PROM_VERSION="94.3.0"
GRAFANA_VERSION="10.5.15"
LOKI_VERSION="6.55.0"
TEMPO_VERSION="1.24.4"
ALLOY_VERSION="1.16.0"
LANGFUSE_VERSION="2.3.1"

helm repo add prometheus-community https://prometheus-community.github.io/helm-charts
helm repo add grafana https://grafana.github.io/helm-charts
helm repo add langfuse https://langfuse.github.io/langfuse-k8s
helm repo update

echo "==> 1. Creating namespaces"
kubectl apply -f "${SCRIPT_DIR}/namespaces.yaml"

echo "==> 2. Installing kube-prometheus-stack (${KUBE_PROM_VERSION}) — installs ServiceMonitor/PrometheusRule CRDs + Owner Grafana"
helm upgrade --install kube-prometheus-stack prometheus-community/kube-prometheus-stack \
  --namespace observability \
  --version "${KUBE_PROM_VERSION}" \
  -f "${SCRIPT_DIR}/values/kube-prometheus-stack.yaml" \
  --wait

echo "==> 3. Applying Kustomize manifests (dashboards, alert rules, alloy config, netpols, Langfuse Postgres + ClickHouse)"
kubectl apply -k "${SCRIPT_DIR}"

echo "==> 4. Installing Public Grafana (${GRAFANA_VERSION}), Loki (${LOKI_VERSION}), Tempo (${TEMPO_VERSION}), Alloy (${ALLOY_VERSION})"
helm upgrade --install grafana-public grafana/grafana \
  --namespace observability \
  --version "${GRAFANA_VERSION}" \
  -f "${SCRIPT_DIR}/values/grafana-public.yaml" \
  --wait

helm upgrade --install loki grafana/loki \
  --namespace observability \
  --version "${LOKI_VERSION}" \
  -f "${SCRIPT_DIR}/values/loki.yaml" \
  --wait

helm upgrade --install tempo grafana/tempo \
  --namespace observability \
  --version "${TEMPO_VERSION}" \
  -f "${SCRIPT_DIR}/values/tempo.yaml" \
  --wait

helm upgrade --install alloy grafana/alloy \
  --namespace observability \
  --version "${ALLOY_VERSION}" \
  -f "${SCRIPT_DIR}/values/alloy.yaml" \
  --wait

echo "==> 5. Waiting for Langfuse Postgres and ClickHouse"
kubectl -n langfuse wait --for=condition=Ready cluster/langfuse-postgres --timeout=300s
kubectl -n langfuse rollout status statefulset/langfuse-clickhouse --timeout=300s

echo "==> 6. Installing Langfuse (${LANGFUSE_VERSION})"
helm upgrade --install langfuse langfuse/langfuse \
  --namespace langfuse \
  --version "${LANGFUSE_VERSION}" \
  -f "${SCRIPT_DIR}/values/langfuse.yaml" \
  --wait

echo "Observability stack installed. Next, apply deploy/k8s/overlays/{prod,staging} so ServiceMonitors/PodMonitors attach."
