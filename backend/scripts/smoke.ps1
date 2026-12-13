param([string]$BaseUrl = 'http://localhost:8080')
$ErrorActionPreference = 'Stop'
if ($PSVersionTable.PSVersion.Major -lt 7) { throw 'Use PowerShell 7 (pwsh).' }
function Call-Api([string]$Method,[string]$Path,[string]$Token = '',[object]$Body = $null) {
    $requestOptions = @{ Method=$Method; Uri="$BaseUrl$Path" }
    if ($Token) { $requestOptions.Headers=@{ Authorization="Bearer $Token" } }
    if ($null -ne $Body) { $requestOptions.ContentType='application/json'; $requestOptions.Body=($Body | ConvertTo-Json -Depth 10) }
    Invoke-RestMethod @requestOptions
}
$suffix = [DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds().ToString()
$seller = Call-Api POST '/api/auth/register' '' @{ login="seller$suffix"; email="seller$suffix@example.test"; password='Smoke-password-123!' }
$buyer = Call-Api POST '/api/auth/register' '' @{ login="buyer$suffix"; email="buyer$suffix@example.test"; password='Smoke-password-123!' }
$rival = Call-Api POST '/api/auth/register' '' @{ login="rival$suffix"; email="rival$suffix@example.test"; password='Smoke-password-123!' }
$topics = Call-Api GET '/api/topics'
$lot = Call-Api POST '/api/lots' $seller.token @{ topic_id=$topics[0].id; title='Тестовый лот'; description='Проверка интеграции веб-клиента' }
$start = [DateTime]::UtcNow.AddSeconds(3)
$auction = Call-Api POST "/api/lots/$($lot.id)/auctions" $seller.token @{ start_price=10000; min_step=1000; deposit_amount=1000; starts_at=$start.ToString('o'); ends_at=$start.AddMinutes(10).ToString('o') }
foreach ($participant in @($buyer,$rival)) {
    $join = Call-Api POST "/api/auctions/$($auction.id)/participations" $participant.token
    $null = Call-Api POST "/api/dev/payments/$($join.payment.id)/confirm" $participant.token
}
for ($attempt=0;$attempt -lt 20;$attempt++) {
    $state = Call-Api GET "/api/auctions/$($auction.id)"
    if ($state.status -eq 'ACTIVE') { break }
    Start-Sleep -Milliseconds 500
}
if ($state.status -ne 'ACTIVE') { throw 'Auction did not start: check worker logs.' }
$null = Call-Api PUT "/api/auctions/$($auction.id)/autobid" $buyer.token @{ initial_amount=10000; max_amount=20000 }
$null = Call-Api POST "/api/auctions/$($auction.id)/bids" $rival.token @{ amount=11000 }
$state = Call-Api GET "/api/auctions/$($auction.id)"
if ($state.current_price -ne 12000 -or $state.leader_id -ne $buyer.user.id) { throw 'Automatic counterbid failed.' }
Write-Output "OK: auction=$($auction.id), current_price=$($state.current_price) kopecks, leader=$($state.leader_id)"
