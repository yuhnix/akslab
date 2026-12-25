# Request: updates, but only on Sunday night

**From:** the booking site | **Approximate duration:** 40 minutes

> Hello, our site runs nicely, thank you. Our security officer noticed that the cluster
> is never updated, and asks us to change that. We do not want to think about it every
> week, so it should happen by itself. But not during the day! Sunday night between
> two and six is fine, there are hardly any visitors then. The site itself must stay
> up, though: there is always someone booking a holiday.

Nothing is broken. A few questions were already answered by phone:

| Question | Answer |
|---|---|
| Which Kubernetes updates? | Patch versions within the current minor version. We plan a new minor version together. |
| And the nodes? | The complete new node image, every week. |
| Which time zone? | 02:00 to 06:00 at UTC+01:00, all year. An hour of difference in summer is fine. |
| What does "stay up" mean? | At least one replica keeps running while a node is replaced. |

## Requirements

- Both kinds of updates are automatic and start only in the agreed window, every week.
- During planned node maintenance at least one replica of the site keeps running, and
  the maintenance is not blocked either.
- The application and its image stay unchanged. Extra replicas are allowed.

You do not have to wait for an update, and you should not upgrade anything by hand.

## Done when

- The cluster has the requested update channels and one window for each.
- The site in namespace `akslab-app` is protected against losing all replicas at once.
- Deployment `bookings` is still Ready.

Use any tool you like: `az`, `kubectl`, k9s, an editor or the Azure Portal.
Run `akslab context` for resource names and the session kubeconfig, and
`akslab check` to validate.
