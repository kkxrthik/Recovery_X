# =============================================================================
# scripts/replication/verify_replication.ps1
# Windows PowerShell version of replication verification suite.
# =============================================================================

param (
    [string]$PrimaryHost = "localhost",
    [int]$PrimaryPort = 5432,
    [string]$Replica1Host = "localhost",
    [int]$Replica1Port = 5433,
    [string]$Replica2Host = "localhost",
    [int]$Replica2Port = 5434,
    [string]$Database = "recoverx",
    [string]$User = "recoverx",
    [string]$Password = "recoverx_pass"
)

$env:PGPASSWORD = $Password

Write-Host "=================================================================" -ForegroundColor Cyan
Write-Host "    RecoverX Streaming Replication Verification (PowerShell)     " -ForegroundColor Cyan
Write-Host "=================================================================" -ForegroundColor Cyan

function Run-Query([string]$HostName, [int]$Port, [string]$Sql) {
    & psql -h $HostName -p $Port -U $User -d $Database -t -A -c $Sql
}

Write-Host "1. Checking Recovery Mode..." -ForegroundColor Yellow
$pRecovery = Run-Query $PrimaryHost $PrimaryPort "SELECT pg_is_in_recovery();"
$r1Recovery = Run-Query $Replica1Host $Replica1Port "SELECT pg_is_in_recovery();"
$r2Recovery = Run-Query $Replica2Host $Replica2Port "SELECT pg_is_in_recovery();"

Write-Host " - Primary ($PrimaryHost`:$PrimaryPort): in_recovery=$pRecovery (Expected: f)"
Write-Host " - Replica 1 ($Replica1Host`:$Replica1Port): in_recovery=$r1Recovery (Expected: t)"
Write-Host " - Replica 2 ($Replica2Host`:$Replica2Port): in_recovery=$r2Recovery (Expected: t)"

Write-Host "`n2. Comparing Row Counts in recoverx.replication_test..." -ForegroundColor Yellow
$pCount = Run-Query $PrimaryHost $PrimaryPort "SELECT count(*) FROM recoverx.replication_test;"
$r1Count = Run-Query $Replica1Host $Replica1Port "SELECT count(*) FROM recoverx.replication_test;"
$r2Count = Run-Query $Replica2Host $Replica2Port "SELECT count(*) FROM recoverx.replication_test;"

Write-Host " - Primary Count:   $pCount"
Write-Host " - Replica 1 Count: $r1Count"
Write-Host " - Replica 2 Count: $r2Count"

Write-Host "`n3. Comparing WAL LSNs and Byte Lag..." -ForegroundColor Yellow
$pLsn = Run-Query $PrimaryHost $PrimaryPort "SELECT pg_current_wal_lsn();"
$r1Lsn = Run-Query $Replica1Host $Replica1Port "SELECT COALESCE(pg_last_wal_replay_lsn()::text, '0/0');"
$r2Lsn = Run-Query $Replica2Host $Replica2Port "SELECT COALESCE(pg_last_wal_replay_lsn()::text, '0/0');"

$r1Lag = Run-Query $PrimaryHost $PrimaryPort "SELECT pg_wal_lsn_diff('$pLsn', '$r1Lsn');"
$r2Lag = Run-Query $PrimaryHost $PrimaryPort "SELECT pg_wal_lsn_diff('$pLsn', '$r2Lsn');"

Write-Host " - Primary Current LSN: $pLsn"
Write-Host " - Replica 1 Replay LSN: $r1Lsn (Lag: $r1Lag bytes)"
Write-Host " - Replica 2 Replay LSN: $r2Lsn (Lag: $r2Lag bytes)"

if ($pCount -eq $r1Count -and $pCount -eq $r2Count -and $pRecovery -eq "f" -and $r1Recovery -eq "t" -and $r2Recovery -eq "t") {
    Write-Host "`n>>> SUCCESS: Streaming replication fully verified across all nodes! <<<" -ForegroundColor Green
    exit 0
} else {
    Write-Host "`n>>> FAILURE: Replication verification failed! <<<" -ForegroundColor Red
    exit 1
}
