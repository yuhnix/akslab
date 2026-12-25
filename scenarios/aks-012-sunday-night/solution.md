# Solution: Only on Sunday Night

## Idea

| Wish | Setting |
|---|---|
| Patch versions of Kubernetes | cluster auto-upgrade channel `patch` |
| New node image every week | node OS upgrade channel `NodeImage` |
| Only on Sunday night | schedules `aksManagedAutoUpgradeSchedule` and `aksManagedNodeOSUpgradeSchedule` |
| The site stays up | a disruption budget that keeps one of two replicas |

## Steps

The windows come first. Otherwise AKS may start an update as soon as the channel is on.

```bash
for schedule in aksManagedAutoUpgradeSchedule aksManagedNodeOSUpgradeSchedule; do
  az aks maintenanceconfiguration add -g "$RESOURCE_GROUP" --cluster-name "$CLUSTER" \
    --name "$schedule" --schedule-type Weekly --day-of-week Sunday --interval-weeks 1 \
    --start-time 02:00 --utc-offset=+01:00 --duration 4
done

az aks update -g "$RESOURCE_GROUP" -n "$CLUSTER" \
  --auto-upgrade-channel patch --node-os-upgrade-channel NodeImage

kubectl apply -f - <<'EOF'
apiVersion: policy/v1
kind: PodDisruptionBudget
metadata:
  name: bookings
  namespace: akslab-app
spec:
  minAvailable: 1
  selector:
    matchLabels:
      app.kubernetes.io/name: bookings
EOF
```

`akslab check` compares moments, so Sunday 01:00 at UTC+00:00 is just as good.

## Expected state

- Channels `patch` and `NodeImage`.
- Two weekly schedules of four hours, from Sunday 02:00 at UTC+01:00.
- A budget with one required replica and one allowed disruption.

## Why not the alternatives?

| Alternative | Problem |
|---|---|
| Channel `stable` or `rapid` | Also moves to another minor version, which the customer wants to plan |
| Channel `SecurityPatch` | Installs security fixes, not the complete weekly node image |
| Only the schedule `default` | Is for the weekly releases of AKS itself, not for these updates |
| `minAvailable: 2` with two replicas | No Pod may ever move, so node updates get stuck |
| A script or a reminder | The customer does not want to think about it |

Tell the customer three things. A window says when updates may *start*; one that is
still running at six o'clock finishes. AKS can deviate for urgent maintenance. And AKS has
no daylight saving time here, so in the summer the window is from three to seven
local time in the Netherlands.
