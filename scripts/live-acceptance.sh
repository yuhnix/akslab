#!/usr/bin/env bash
# Live acceptance of AKS-001 for one backend. THIS COSTS MONEY: it creates a real
# AKS cluster in the enrolled subscription for roughly an hour.
#
# Usage: AKSLAB_LIVE=yes scripts/live-acceptance.sh terraform|bicep
#
# Needs an initialized AKSLab configuration with a healthy expiry service. The cost
# limits of that configuration apply; this script never overrides them. Destruction
# always runs, and the cloud-side expiry is the safety net if it cannot.
set -euo pipefail
cd "$(dirname "$0")/.."
backend=${1:?usage: live-acceptance.sh terraform|bicep}
[[ $backend == terraform || $backend == bicep ]] || { echo "unknown backend: $backend" >&2; exit 2; }
[[ ${AKSLAB_LIVE:-} == yes ]] || { echo "refusing: set AKSLAB_LIVE=yes to approve a paid deployment" >&2; exit 3; }

akslab=${AKSLAB_BIN:-bin/akslab}
out=evidence/$backend-$(date -u +%Y%m%dT%H%M%SZ)
mkdir -p "$out"
started=no

step() { echo "== $(date -u +%H:%M:%S) $*" | tee -a "$out/steps.txt"; }

cleanup() {
  code=$?
  trap - EXIT
  if [[ $started == yes ]]; then
    step "destroy"
    if [[ $("$akslab" status --json | jq '.data == null') == true ]]; then
      step "no active session is left"
    elif "$akslab" destroy --yes --json >"$out/destroy.json"; then
      step "destroyed and verified"
    else
      step "CLEANUP INCOMPLETE; see docs/cost-and-safety.md#emergency-manual-cleanup"
      code=5
    fi
  fi
  exit "$code"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

# check <expected exit code> <name>
check() {
  local code=0
  "$akslab" check --json >"$out/$2.json" || code=$?
  step "check $2: exit $code, expected $1"
  [[ $code == "$1" ]]
}

"$akslab" --version | tee "$out/version.txt"
step "doctor and estimate"
"$akslab" doctor --json >"$out/doctor.json"
"$akslab" estimate aks-001 --iac "$backend" --ttl 2h --json >"$out/estimate.json"

step "start with $backend"
started=yes
"$akslab" start aks-001 --iac "$backend" --ttl 2h --yes --json >"$out/start.json"
check 4 before-repair

vars=$("$akslab" context --shell)
eval "$vars"
az account set --subscription "$SUBSCRIPTION_ID"
registry_id=$(az acr show -g "$RESOURCE_GROUP" -n "$REGISTRY" --query id -o tsv)

step "forbidden workaround: admin user"
az acr update -n "$REGISTRY" --admin-enabled true -o none
check 4 admin-user
az acr update -n "$REGISTRY" --admin-enabled false -o none

step "reference repair"
kubelet=$(az aks show -g "$RESOURCE_GROUP" -n "$CLUSTER" --query identityProfile.kubeletidentity.objectId -o tsv)
az role assignment create --assignee-object-id "$kubelet" --assignee-principal-type ServicePrincipal \
  --role AcrPull --scope "$registry_id" -o none
for attempt in $(seq 10); do # role assignments take minutes to propagate
  kubectl -n "$NAMESPACE" rollout restart deployment/inventory-api >/dev/null
  kubectl -n "$NAMESPACE" rollout status deployment/inventory-api --timeout=90s >/dev/null 2>&1 && break
  step "not ready yet (attempt $attempt)"
done
check 0 after-repair
check 0 repeated
step "accepted: $backend"
