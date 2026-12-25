<#
.SYNOPSIS
    Deletes expired AKSLab sessions, independently of any workstation.

.DESCRIPTION
    Runs hourly in Azure Automation as the account's managed identity. It uses only
    REST calls, so it needs no PowerShell modules.

    A resource group is deleted only if ALL of these hold:
      1. the session registry holds an open record that is expired or being removed;
      2. the record is consistent: this subscription and tenant, and the exact group
         names that belong to its session ID;
      3. the group's tags carry the record's session ID and nonce;
      4. Azure RBAC allows it, which is granted per session group by the CLI.
    Any mismatch is recorded as a conflict and nothing is deleted.

    See janitor/README.md. Tested by test/integration/janitor_test.go.
#>
param(
    [Parameter(Mandatory)] [string] $SubscriptionId,
    [Parameter(Mandatory)] [string] $TenantId,
    [Parameter(Mandatory)] [string] $TableEndpoint,
    [Parameter(Mandatory)] [string] $TableName,
    [Parameter(Mandatory)] [string] $RunbookVersion,
    [ValidateSet('Sweep', 'DryRun')] [string] $Mode = 'DryRun',
    [string] $ArmEndpoint = 'https://management.azure.com',
    [int] $RetryDelaySeconds = 5
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'

$script:Tokens = @{}

function Get-Token([string] $Resource) {
    if (-not $script:Tokens.ContainsKey($Resource)) {
        $uri = '{0}?resource={1}' -f $env:IDENTITY_ENDPOINT, [uri]::EscapeDataString($Resource)
        $answer = Invoke-RestMethod -Uri $uri -Headers @{ 'X-IDENTITY-HEADER' = $env:IDENTITY_HEADER; 'Metadata' = 'True' }
        $script:Tokens[$Resource] = $answer.access_token
    }
    return $script:Tokens[$Resource]
}

# Returns Status, Headers and Body. Throws only when Azure keeps failing.
function Invoke-Api([string] $Method, [string] $Uri, [string] $Resource, [hashtable] $Headers = @{}, $Body = $null) {
    $request = @{
        Method = $Method; Uri = $Uri; SkipHttpErrorCheck = $true; SkipHeaderValidation = $true; TimeoutSec = 60
        Headers = $Headers + @{ Authorization = 'Bearer ' + (Get-Token $Resource) }
    }
    if ($null -ne $Body) {
        $request.Body = $Body | ConvertTo-Json -Depth 5 -Compress
        $request.ContentType = 'application/json'
    }
    for ($attempt = 1; ; $attempt++) {
        $response = Invoke-WebRequest @request
        $status = [int] $response.StatusCode
        if (($status -ne 429 -and $status -lt 500) -or $attempt -eq 4) { break }
        Start-Sleep -Seconds ($RetryDelaySeconds * $attempt)
    }
    if ($status -eq 429 -or $status -ge 500) { throw "HTTP $status from $Method $(([uri] $Uri).AbsolutePath)" }
    $parsed = $null
    $text = if ($response.Content -is [byte[]]) { [Text.Encoding]::UTF8.GetString($response.Content) } else { [string] $response.Content }
    if ($text) { $parsed = $text | ConvertFrom-Json -AsHashtable }
    return @{ Status = $status; Headers = $response.Headers; Body = $parsed }
}

function Invoke-Arm([string] $Method, [string] $Path, [string] $ApiVersion, [string] $Query = '') {
    return Invoke-Api -Method $Method -Uri "$ArmEndpoint$Path`?api-version=$ApiVersion$Query" -Resource 'https://management.azure.com/'
}

function Invoke-Table([string] $Method, [string] $Path, [hashtable] $Headers = @{}, $Body = $null) {
    $all = $Headers + @{
        'Accept' = 'application/json;odata=fullmetadata'; 'x-ms-version' = '2020-12-06'
        'DataServiceVersion' = '3.0'; 'x-ms-date' = [DateTime]::UtcNow.ToString('R')
    }
    return Invoke-Api -Method $Method -Uri "$TableEndpoint/$TableName$Path" -Resource 'https://storage.azure.com/' -Headers $all -Body $Body
}

function Get-Field([hashtable] $Table, [string] $Name) {
    if ($null -ne $Table -and $Table.ContainsKey($Name)) { return $Table[$Name] }
    return $null
}

function Get-UtcNow { return [DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ') }

# ConvertFrom-Json turns ISO timestamps into DateTime values by itself.
function ConvertTo-Utc($Value) {
    if ($Value -is [DateTime]) { return $Value.ToUniversalTime() }
    $styles = [Globalization.DateTimeStyles]::AdjustToUniversal -bor [Globalization.DateTimeStyles]::AssumeUniversal
    return [DateTime]::ParseExact([string] $Value, 'yyyy-MM-ddTHH:mm:ssZ', [Globalization.CultureInfo]::InvariantCulture, $styles)
}

function Get-OpenSession {
    $filter = [uri]::EscapeDataString("PartitionKey eq 'session' and Phase ne 'DESTROYED'")
    $next = ''
    do {
        $page = Invoke-Table -Method Get -Path "()?`$filter=$filter$next"
        if ($page.Status -ne 200) { throw "The session registry answered HTTP $($page.Status)" }
        foreach ($record in $page.Body['value']) { $record }
        $next = ''
        if ($page.Headers.ContainsKey('x-ms-continuation-NextPartitionKey')) {
            $next = '&NextPartitionKey=' + [uri]::EscapeDataString(@($page.Headers['x-ms-continuation-NextPartitionKey'])[0])
            if ($page.Headers.ContainsKey('x-ms-continuation-NextRowKey')) {
                $next += '&NextRowKey=' + [uri]::EscapeDataString(@($page.Headers['x-ms-continuation-NextRowKey'])[0])
            }
        }
    } while ($next)
}

function Set-Session([hashtable] $Record, [string] $Phase, [string] $LastError) {
    if ($Mode -eq 'DryRun') { return }
    $key = "(PartitionKey='session',RowKey='$($Record['RowKey'])')"
    $change = @{ Phase = $Phase; LastError = $LastError; UpdatedAt = Get-UtcNow }
    $result = Invoke-Table -Method Patch -Path $key -Headers @{ 'If-Match' = $Record['odata.etag'] } -Body $change
    # 412: the CLI changed the record meanwhile; the next sweep sees the new state.
    if ($result.Status -notin 200, 204, 412) { throw "Updating the registry failed with HTTP $($result.Status)" }
}

# Returns a description of the first inconsistency, or nothing.
function Test-Identity([hashtable] $Record) {
    $id = [string] (Get-Field $Record 'RowKey')
    if ($id -cnotmatch '^[a-z0-9]{10}$') { return 'invalid session ID' }
    if ((Get-Field $Record 'SubscriptionId') -ne $SubscriptionId) { return 'record belongs to another subscription' }
    if ((Get-Field $Record 'TenantId') -ne $TenantId) { return 'record belongs to another tenant' }
    if ((Get-Field $Record 'ResourceGroupName') -cne "rg-akslab-$id") { return 'unexpected resource group name' }
    if ((Get-Field $Record 'NodeResourceGroupName') -cne "rg-akslab-$id-nodes") { return 'unexpected node resource group name' }
    if ([string] (Get-Field $Record 'Nonce') -cnotmatch '^[0-9a-f]{32}$') { return 'missing nonce' }
}

function Get-Group([string] $Name) {
    $group = Invoke-Arm -Method Get -Path "/subscriptions/$SubscriptionId/resourceGroups/$Name" -ApiVersion '2024-07-01'
    if ($group.Status -eq 404) { return $null }
    if ($group.Status -ne 200) { throw "Reading $Name failed with HTTP $($group.Status)" }
    return $group.Body
}

function Remove-Group([string] $Name) {
    $path = "/subscriptions/$SubscriptionId/resourceGroups/$Name"
    # Running deployments could recreate resources. Failing to cancel is not fatal.
    $running = Invoke-Arm -Method Get -Path "$path/providers/Microsoft.Resources/deployments" -ApiVersion '2024-07-01' -Query ("&`$filter=" + [uri]::EscapeDataString("provisioningState eq 'Running'"))
    if ($running.Status -eq 200) {
        foreach ($deployment in $running.Body['value']) {
            $null = Invoke-Arm -Method Post -Path "$path/providers/Microsoft.Resources/deployments/$($deployment['name'])/cancel" -ApiVersion '2024-07-01'
        }
    }
    $result = Invoke-Arm -Method Delete -Path $path -ApiVersion '2024-07-01'
    if ($result.Status -notin 200, 202, 204, 404) {
        $code = Get-Field (Get-Field $result.Body 'error') 'code'
        throw "Deleting $Name was refused with HTTP $($result.Status) $code"
    }
}

# Handles one session. Returns 'conflict' for an ownership mismatch.
function Invoke-Session([hashtable] $Record) {
    $id = [string] (Get-Field $Record 'RowKey')
    $problem = Test-Identity $Record
    if ($problem) {
        Write-Output "CONFLICT $id`: $problem; nothing deleted"
        Set-Session $Record 'CONFLICT' $problem
        return 'conflict'
    }
    $phase = $Record['Phase']
    $expires = ConvertTo-Utc $Record['ExpiresAt']
    if ($expires -gt [DateTime]::UtcNow -and $phase -notin 'DESTROYING', 'CLEANUP_PENDING') {
        Write-Output "KEEP $id`: expires $($expires.ToString('u'))"
        return
    }

    $name = $Record['ResourceGroupName']
    $group = Get-Group $name
    if ($null -ne $group) {
        $tags = Get-Field $group 'tags'
        if ((Get-Field $tags 'akslab-managed') -cne 'true' -or (Get-Field $tags 'akslab-session') -cne $id -or (Get-Field $tags 'akslab-nonce') -cne $Record['Nonce']) {
            $problem = 'resource group tags do not match the registry'
            Write-Output "CONFLICT $id`: $problem; nothing deleted"
            Set-Session $Record 'CONFLICT' $problem
            return 'conflict'
        }
        if ($Mode -eq 'DryRun') { Write-Output "WOULD DELETE $name"; return }
        if ($group['properties']['provisioningState'] -ne 'Deleting') { Remove-Group $name }
        Write-Output "DELETING $name"
        Set-Session $Record 'CLEANUP_PENDING' 'deletion requested'
        return
    }

    $nodeName = $Record['NodeResourceGroupName']
    $node = Get-Group $nodeName
    if ($null -eq $node) {
        Write-Output "GONE $id"
        Set-Session $Record 'DESTROYED' ''
        return
    }
    # AKS removes its node group itself. Only step in for a leftover that an earlier
    # sweep already saw, and only if AKS recorded a cluster of this session as owner.
    $owner = "/subscriptions/$SubscriptionId/resourceGroups/$name/providers/Microsoft.ContainerService/managedClusters/"
    if (-not ([string] (Get-Field $node 'managedBy')).StartsWith($owner, [StringComparison]::OrdinalIgnoreCase)) {
        $problem = 'node resource group is not managed by a cluster of this session'
        Write-Output "CONFLICT $id`: $problem; nothing deleted"
        Set-Session $Record 'CONFLICT' $problem
        return 'conflict'
    }
    if ($Mode -eq 'DryRun') { Write-Output "WOULD DELETE $nodeName if AKS does not"; return }
    if ($phase -eq 'CLEANUP_PENDING' -and $node['properties']['provisioningState'] -ne 'Deleting') {
        Remove-Group $nodeName
        Write-Output "DELETING $nodeName"
    }
    Set-Session $Record 'CLEANUP_PENDING' 'waiting for the node resource group'
}

Write-Output "AKSLab janitor $RunbookVersion, mode $Mode, $(Get-UtcNow)"
$seen = 0
$failures = 0
foreach ($record in @(Get-OpenSession)) {
    $seen++
    try {
        $result = @(Invoke-Session $record)
        $result | Where-Object { $_ -cne 'conflict' } | Write-Output
        if ($result -ccontains 'conflict') { $failures++ }
    }
    catch {
        # One broken session must not keep the others alive.
        $failures++
        Write-Output "FAILED $($record['RowKey']): $($_.Exception.Message)"
        try { Set-Session $record 'CLEANUP_PENDING' $_.Exception.Message } catch { Write-Output "FAILED to record the error: $($_.Exception.Message)" }
    }
}

# The heartbeat proves to the CLI that expiry works. It is written last, so a sweep
# that cannot read the registry never looks healthy.
$beat = @{ RunbookVersion = $RunbookVersion }
if ($Mode -eq 'DryRun') { $beat.LastDryRunAt = Get-UtcNow }
else { $beat.LastSweepAt = Get-UtcNow; $beat.SessionsSeen = $seen; $beat.Failures = $failures }
$result = Invoke-Table -Method Patch -Path "(PartitionKey='janitor',RowKey='heartbeat')" -Body $beat
if ($result.Status -notin 200, 204) { throw "Writing the heartbeat failed with HTTP $($result.Status)" }
Write-Output "Done: $seen open sessions, $failures failures"
