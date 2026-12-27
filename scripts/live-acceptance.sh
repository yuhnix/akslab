#!/usr/bin/env bash
# Live acceptance of one scenario on one backend. THIS COSTS MONEY: it creates a
# real AKS cluster in the enrolled subscription for one to two hours.
#
# Usage: AKSLAB_LIVE=yes scripts/live-acceptance.sh terraform|bicep [aks-001 ... aks-044]
#        AKSLAB_LIVE=yes scripts/live-acceptance.sh manual aks-014
#
# Needs an initialized AKSLab configuration with a healthy expiry service. The cost
# limits of that configuration apply; this script never overrides them. Destruction
# always runs, and the cloud-side expiry is the safety net if it cannot.
set -euo pipefail
cd "$(dirname "$0")/.."
usage="usage: live-acceptance.sh terraform|bicep [aks-NNN], or: manual aks-014"
backend=${1:?$usage}
scenario=${2:-aks-001}
[[ $backend:$scenario =~ ^(terraform|bicep):aks-0(0[1-9]|1[0-35-9]|2[0-9]|3[0-9]|4[0-4])$|^manual:aks-014$ ]] || { echo "$usage" >&2; exit 2; }
[[ ${AKSLAB_LIVE:-} == yes ]] || { echo "refusing: set AKSLAB_LIVE=yes to approve a paid deployment" >&2; exit 3; }

akslab=${AKSLAB_BIN:-bin/akslab}
out=evidence/$scenario-$backend-$(date -u +%Y%m%dT%H%M%SZ)
mkdir -p "$out"
started=no
case $scenario in
aks-007 | aks-010 | aks-014 | aks-03[3-9] | aks-040) ttl=3h ;;
*) ttl=2h ;;
esac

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

# Role assignments, routes and new nodes need minutes to take effect.
check_until_passed() {
  local attempt
  for attempt in $(seq 12); do
    if check 0 "after-repair-$attempt"; then return; fi
    sleep 30
  done
  step "the reference repair was not accepted"
  return 1
}

azg() { az "$@" -g "$RESOURCE_GROUP"; }
vnet_id() { azg network vnet show -n "$1" --query id -o tsv; }
principal() { azg identity show -n "$IDENTITY" --query principalId -o tsv; }
grant() { # <role> <principal> <scope>
  az role assignment create --role "$1" --assignee-object-id "$2" --assignee-principal-type ServicePrincipal --scope "$3" -o none
}
link_zone() { # <resource group> <zone> <name> <vnet>
  az network private-dns link vnet create -g "$1" --zone-name "$2" --name "$3" \
    --registration-enabled false --virtual-network "$(vnet_id "$4")" -o none
}
allow() { # <collection group> <rule arguments...>
  local group=$1
  shift
  azg network firewall policy rule-collection-group create --policy-name "$FIREWALL_POLICY" --name "$group" --priority 300 -o none
  azg network firewall policy rule-collection-group collection add-filter-collection --policy-name "$FIREWALL_POLICY" \
    --rule-collection-group-name "$group" --name "$group" --collection-priority 300 --action Allow \
    --source-addresses 10.20.0.0/24 "$@" -o none
}
nodepool() { # <arguments...>
  azg aks nodepool add --cluster-name "$CLUSTER" -n apps --mode User --node-vm-size "$SMALL_NODE_SIZE" --node-count 1 "$@" -o none
}

# A workaround that must be refused, before the repair.
workaround_aks-001() {
  az acr update -n "$REGISTRY" --admin-enabled true -o none
  check 4 admin-user
  az acr update -n "$REGISTRY" --admin-enabled false -o none
}

# The reference repairs, as in each solution.md.
repair_aks-001() {
  local kubelet attempt
  kubelet=$(azg aks show -n "$CLUSTER" --query identityProfile.kubeletidentity.objectId -o tsv)
  grant AcrPull "$kubelet" "$(azg acr show -n "$REGISTRY" --query id -o tsv)"
  for attempt in $(seq 10); do
    kubectl -n "$NAMESPACE" rollout restart deployment/inventory-api >/dev/null
    kubectl -n "$NAMESPACE" rollout status deployment/inventory-api --timeout=90s >/dev/null 2>&1 && break
    step "not ready yet (attempt $attempt)"
  done
}
repair_aks-002() {
  kubectl -n "$NAMESPACE" scale deployment/ledger --replicas=0
  kubectl -n "$NAMESPACE" delete pvc ledger-data
  kubectl delete storageclass ledger-disk
  kubectl apply -f - <<EOF
apiVersion: v1
kind: PersistentVolumeClaim
metadata: {name: ledger-data, namespace: $NAMESPACE}
spec:
  accessModes: [ReadWriteOnce]
  storageClassName: managed-csi
  resources: {requests: {storage: 4Gi}}
EOF
  kubectl -n "$NAMESPACE" scale deployment/ledger --replicas=1
}
repair_aks-003() {
  nodepool --labels workload=apps --node-taints workload=apps:NoSchedule --enable-cluster-autoscaler --min-count 1 --max-count 2
  kubectl -n "$NAMESPACE" patch deployment reports --type merge \
    -p '{"spec":{"template":{"spec":{"tolerations":[{"key":"workload","operator":"Equal","value":"apps","effect":"NoSchedule"}]}}}}'
}
repair_aks-004() {
  azg identity federated-credential update --identity-name "$IDENTITY" --name orders-api \
    --issuer "$(azg aks show -n "$CLUSTER" --query oidcIssuerProfile.issuerUrl -o tsv)" \
    --audiences api://AzureADTokenExchange --subject "system:serviceaccount:$NAMESPACE:orders-api" -o none
  grant "Key Vault Secrets User" "$(principal)" "$(az keyvault show -n "$VAULT" --query id -o tsv)"
}
repair_aks-005() {
  azg network vnet subnet create --vnet-name "$VNET" -n snet-apps --address-prefixes 10.20.4.0/22 -o none
  nodepool --vnet-subnet-id "$(azg network vnet subnet show --vnet-name "$VNET" -n snet-apps --query id -o tsv)"
}
repair_aks-006() {
  grant "Azure Kubernetes Service RBAC Writer" "$(principal)" "$(azg aks show -n "$CLUSTER" --query id -o tsv)/namespaces/$NAMESPACE"
}
repair_aks-007() {
  local current next
  kubectl -n "$NAMESPACE" patch pdb storefront --type merge -p '{"spec":{"minAvailable":1}}'
  current=$(azg aks show -n "$CLUSTER" --query currentKubernetesVersion -o tsv)
  next="1.$(($(cut -d. -f2 <<<"$current") + 1))"
  step "upgrading from $current to $next"
  azg aks upgrade -n "$CLUSTER" --kubernetes-version "$next" --yes -o none
}
repair_aks-008() {
  link_zone "$NODE_RESOURCE_GROUP" "$(az network private-dns zone list -g "$NODE_RESOURCE_GROUP" --query '[0].name' -o tsv)" management "$MANAGEMENT_VNET"
}
repair_aks-009() {
  allow price-sync --rule-name retail-prices --rule-type ApplicationRule --protocols Https=443 --target-fqdns prices.azure.com
}
repair_aks-010() {
  local firewall_ip
  firewall_ip=$(azg network firewall show -n "$FIREWALL" --query 'ipConfigurations[0].privateIPAddress' -o tsv)
  link_zone "$RESOURCE_GROUP" "$DNS_ZONE" cluster "$VNET"
  azg network vnet peering create -n hub-to-data --vnet-name "$HUB_VNET" --remote-vnet "$(vnet_id "$DATA_VNET")" --allow-vnet-access --allow-forwarded-traffic -o none
  azg network vnet peering create -n data-to-hub --vnet-name "$DATA_VNET" --remote-vnet "$(vnet_id "$HUB_VNET")" --allow-vnet-access --allow-forwarded-traffic -o none
  azg network route-table route create --route-table-name "$ROUTE_TABLE" -n cluster-network --address-prefix 10.20.0.0/16 \
    --next-hop-type VirtualAppliance --next-hop-ip-address "$firewall_ip" -o none
  allow orders --rule-name orders --rule-type NetworkRule --ip-protocols TCP --destination-addresses 10.40.0.0/24 --destination-ports 8080
}

repair_aks-011() {
  kubectl apply -f - <<EOF
apiVersion: storage.k8s.io/v1
kind: StorageClass
metadata: {name: documents}
provisioner: file.csi.azure.com
parameters: {skuName: Standard_LRS}
reclaimPolicy: Retain
---
apiVersion: v1
kind: PersistentVolumeClaim
metadata: {name: documents, namespace: $NAMESPACE}
spec:
  accessModes: [ReadWriteMany]
  storageClassName: documents
  resources: {requests: {storage: 5Gi}}
EOF
  kubectl -n "$NAMESPACE" patch deployment documents \
    -p '{"spec":{"template":{"spec":{"volumes":[{"name":"data","emptyDir":null,"persistentVolumeClaim":{"claimName":"documents"}}]}}}}'
}
repair_aks-012() {
  local schedule
  for schedule in aksManagedAutoUpgradeSchedule aksManagedNodeOSUpgradeSchedule; do
    azg aks maintenanceconfiguration add --cluster-name "$CLUSTER" --name "$schedule" --schedule-type Weekly \
      --day-of-week Sunday --interval-weeks 1 --start-time 02:00 --utc-offset=+01:00 --duration 4 -o none
  done
  azg aks update -n "$CLUSTER" --auto-upgrade-channel patch --node-os-upgrade-channel NodeImage -o none
  kubectl -n "$NAMESPACE" create poddisruptionbudget bookings --min-available=1 --selector=app.kubernetes.io/name=bookings
}
repair_aks-013() {
  azg network public-ip create -n pip-price-feed --sku Standard --allocation-method Static --version IPv4 -o none
  grant "Network Contributor" "$(azg aks show -n "$CLUSTER" --query identity.principalId -o tsv)" "$(az group show -n "$RESOURCE_GROUP" --query id -o tsv)"
  kubectl apply -f - <<EOF
apiVersion: v1
kind: Service
metadata:
  name: price-feed-partner
  namespace: $NAMESPACE
  annotations:
    service.beta.kubernetes.io/azure-load-balancer-resource-group: $RESOURCE_GROUP
    service.beta.kubernetes.io/azure-pip-name: pip-price-feed
spec:
  type: LoadBalancer
  loadBalancerSourceRanges: [203.0.113.0/24]
  selector: {app.kubernetes.io/name: price-feed}
  ports: [{name: http, port: 80, targetPort: http}]
EOF
}

# From AKS-015 on, the reference repair is the text of solution.md itself, without the
# lines that wait forever or show what is refused.
documented_repair() {
  local dirs=("scenarios/$scenario"-*)
  awk '/^```bash/{on=1; next} /^```/{on=0} on' "${dirs[0]}/solution.md" | grep -v -e '--watch' -e '--privileged' >"$out/repair.sh"
  bash -euo pipefail "$out/repair.sh" >>"$out/commands.txt" 2>&1
}

# Runs the commands of a tutorial exactly as documented, without the lines that wait for a
# person. AKS-014 and AKS-036 need a signed-in user.
steps() { # <first step> <last step>
  local dirs=("scenarios/$scenario"-*)
  awk -v from="$1" -v to="$2" '/^## /{n++} /^```bash/{on=1; next} /^```/{on=0} on && n>=from && n<=to' \
    "${dirs[0]}/steps.md" | grep -v -e ' -w ' -e '--watch' -e '| less$' -e '8080:8080$' -e 'can-i' >"$out/steps-$1.sh"
  bash -euo pipefail "$out/steps-$1.sh" >>"$out/commands.txt" 2>&1
}
repair_aks-014() {
  local attempt
  steps 1 3
  steps 4 4 || step "no access yet"
  for attempt in $(seq 20); do
    kubectl get nodes >/dev/null 2>&1 && break
    step "waiting for the role (attempt $attempt)"
    sleep 30
  done
  steps 5 6
}
repair_aks-033() { steps 1 4; }
repair_aks-034() { steps 1 5; }
repair_aks-035() { steps 1 4; } # step five shows what is refused
repair_aks-036() { steps 1 5; }
repair_aks-037() { steps 1 5; }
repair_aks-038() {
  local attempt
  steps 1 2
  for attempt in $(seq 5); do
    kubectl -n akslab-app delete job investigate --ignore-not-found
    if steps 3 3; then break; fi
    step "the agent has not succeeded yet (attempt $attempt)"
  done
  steps 4 4
}
repair_aks-039() { steps 1 5; }
repair_aks-040() {
  local attempt
  steps 1 2
  for attempt in $(seq 5); do
    kubectl -n akslab-app delete job index --ignore-not-found
    if steps 3 3; then break; fi
    step "the index is not ready yet (attempt $attempt)"
  done
  steps 4 4
  for attempt in $(seq 3); do # a language model does not always answer the same
    kubectl -n akslab-app delete job exam --ignore-not-found
    if steps 5 5 && grep -q '"right": 4' <<<"$(kubectl -n akslab-app logs job/exam)"; then break; fi
    step "the exam has not been passed yet (attempt $attempt)"
  done
}

az extension add --name azure-firewall --upgrade --only-show-errors
"$akslab" --version | tee "$out/version.txt"
step "doctor and estimate"
"$akslab" doctor --json >"$out/doctor.json"
"$akslab" estimate "$scenario" --iac "$backend" --ttl "$ttl" --json >"$out/estimate.json"

step "start $scenario with $backend"
started=yes
"$akslab" start "$scenario" --iac "$backend" --ttl "$ttl" --yes --json >"$out/start.json"
check 4 before-repair

vars=$("$akslab" context --shell)
eval "$vars"
az account set --subscription "$SUBSCRIPTION_ID"

if declare -F "workaround_$scenario" >/dev/null; then
  step "forbidden workaround"
  "workaround_$scenario"
fi
step "reference repair"
if declare -F "repair_$scenario" >/dev/null; then "repair_$scenario"; else documented_repair; fi
check_until_passed
check 0 repeated
step "accepted: $scenario with $backend"
