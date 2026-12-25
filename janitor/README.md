# Janitor

`runbook/Invoke-AksLabJanitor.ps1` removes expired sessions from inside Azure. It
runs every hour in the Automation account of `rg-akslab-control`, as that account's
managed identity, and has no dependency on any workstation.

## What it may do

| Scope | Role | Purpose |
|---|---|---|
| Registry storage account | Storage Table Data Contributor | read sessions, record results |
| Subscription | custom: `Microsoft.Resources/subscriptions/resourceGroups/read` only | see whether a group still exists |
| Each session and node resource group | Contributor | delete that group |

The last grant is made by `akslab start` **before** the deployment and disappears
with the group. The janitor therefore cannot delete anything AKSLab did not hand to
it, whatever the registry says. Contributor is broader than deletion needs;
replacing it is a follow-up once deletion with a narrower role is proven live.

## What it does

For each open record: check the record itself, then the group's tags and nonce, then
delete, then wait for proof (404) that both groups are gone. Any mismatch becomes
`CONFLICT` and nothing is deleted. A failure in one session does not stop the others.
The heartbeat is written last; `akslab start` refuses to run when it is older than
2.5 hours, reports failures or belongs to another runbook version.

With an hourly schedule, an expired session is noticed within about an hour. The
estimate includes that margin.

## Test

`go test ./test/integration` runs the real script against simulated Azure APIs.
`make test-azurite` adds a real Table Storage implementation.
