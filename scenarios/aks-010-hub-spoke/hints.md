# Hints

## Hint 1

Work in the order of a request: name, route there, permission, route back. The readiness
message of the portal shows the curl exit code. 6 is "cannot resolve", 28 is "no answer
in time". Solve what it says and look at the next message.

## Hint 2

Peering is not transitive: two spokes on one hub do not see each other. They need a
device in the hub that forwards, and a peering accepts forwarded traffic only if you
allow it (`--allow-forwarded-traffic`). A peering must also be made from both sides.

## Hint 3

If the request arrives and the answer never does, look at the way back. What does the
route table of `snet-data` say about `10.20.0.0/24`? A stateful firewall drops half
conversations. This is not web traffic to a public name, so use a network rule.
