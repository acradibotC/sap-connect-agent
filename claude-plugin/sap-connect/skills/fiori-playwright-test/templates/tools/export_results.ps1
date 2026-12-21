<#
.SYNOPSIS
  Ghi kết quả Playwright (results\results.json) vào sheet "Playwright run <ngày>" của
  Testcases.xlsx bằng Excel COM.

.DESCRIPTION
  Cột: Test ID | Issue | Mô tả | Kết quả | Thời gian | Lỗi | Evidence
  - Kết quả: OK / NG / Blocked / Lỗi đã biết (test.fail) / Bỏ qua / OK (flaky)
  - Không ghi đè sheet cũ: nếu sheet cùng ngày đã có, thêm giờ phút vào tên.
  - Kiểm file không bị khóa và mở được ở chế độ ghi (ReadOnly = False) trước khi ghi.
  - Đóng Excel (Quit) trong mọi trường hợp.

.EXAMPLE
  powershell -ExecutionPolicy Bypass -File .\tools\export_results.ps1
  powershell -ExecutionPolicy Bypass -File .\tools\export_results.ps1 -Workbook C:\temp\copy.xlsx -DryRun
#>
param(
  [string]$ResultsJson = (Join-Path $PSScriptRoot '..\results\results.json'),
  [string]$Workbook = (Join-Path $PSScriptRoot '..\..\Testcases.xlsx'),
  [string]$SheetName = '',
  [switch]$DryRun
)

$ErrorActionPreference = 'Stop'
$ResultsJson = [System.IO.Path]::GetFullPath($ResultsJson)
$Workbook = [System.IO.Path]::GetFullPath($Workbook)

if (-not (Test-Path -LiteralPath $ResultsJson)) { throw "Không có file kết quả: $ResultsJson (chạy npx playwright test trước)." }
if (-not (Test-Path -LiteralPath $Workbook)) { throw "Không có workbook: $Workbook" }

$report = Get-Content -LiteralPath $ResultsJson -Raw -Encoding UTF8 | ConvertFrom-Json

function Remove-Ansi([string]$s) {
  if (-not $s) { return '' }
  return ($s -replace '\u001b\[[0-9;]*[A-Za-z]', '')
}

function Get-AllSpecs($suite) {
  foreach ($sp in @($suite.specs)) { if ($sp) { $sp } }
  foreach ($s in @($suite.suites)) { if ($s) { Get-AllSpecs $s } }
}

function Get-Annotation($list, [string]$type) {
  $hit = @($list | Where-Object { $_ -and $_.type -eq $type })
  if ($hit.Count -gt 0) { return (($hit | ForEach-Object { $_.description }) -join '; ') }
  return ''
}

$evidenceRoot = Join-Path (Split-Path $ResultsJson -Parent) 'evidence'
$wbDir = Split-Path $Workbook -Parent

$rows = New-Object System.Collections.Generic.List[object]
foreach ($top in @($report.suites)) {
  foreach ($spec in (Get-AllSpecs $top)) {
    foreach ($t in @($spec.tests)) {
      if (-not $t -or $t.projectName -eq 'setup') { continue }
      $results = @($t.results | Where-Object { $_ })
      $last = if ($results.Count -gt 0) { $results[$results.Count - 1] } else { $null }
      $ann = @()
      $ann += @($t.annotations)
      foreach ($r in $results) { if ($r.annotations) { $ann += @($r.annotations) } }

      $testId = Get-Annotation $ann 'testId'
      if (-not $testId) { $testId = ($spec.title -split '\s+')[0] }
      $issue = Get-Annotation $ann 'issue'
      $desc = Get-Annotation $ann 'mo-ta'
      if (-not $desc) { $desc = $spec.title }

      $errText = ''
      if ($last) {
        $msgs = @()
        if ($last.error -and $last.error.message) { $msgs += $last.error.message }
        foreach ($e in @($last.errors)) { if ($e -and $e.message -and ($msgs -notcontains $e.message)) { $msgs += $e.message } }
        $errText = Remove-Ansi (($msgs -join "`n").Trim())
      }

      switch ($t.status) {
        'expected' { $kq = if ($t.expectedStatus -eq 'failed') { 'Lỗi đã biết (test.fail)' } else { 'OK' } }
        'flaky' { $kq = 'OK (flaky)' }
        'skipped' { $kq = 'Bỏ qua' }
        default { $kq = if ($errText -match 'BLOCKED:') { 'Blocked' } else { 'NG' } }
      }

      $durMs = 0
      foreach ($r in $results) { $durMs += [double]$r.duration }
      $ts = [TimeSpan]::FromMilliseconds($durMs)
      $startTime = if ($last -and $last.startTime) { ([DateTime]$last.startTime).ToLocalTime().ToString('yyyy-MM-dd HH:mm') } else { '' }
      $dur = '{0} ({1:00}:{2:00})' -f $startTime, [math]::Floor($ts.TotalMinutes), $ts.Seconds

      $notes = @()
      foreach ($type in @('product', 'khong-kiem-duoc', 'fail')) {
        $v = Get-Annotation $ann $type
        if ($v) { $notes += "[$type] $v" }
      }
      $errCell = (@($notes) + @($errText) | Where-Object { $_ }) -join "`n"
      if ($errCell.Length -gt 3000) { $errCell = $errCell.Substring(0, 3000) + ' …' }

      $evDir = Join-Path $evidenceRoot (($testId -replace '[^\w.-]+', '_'))
      $evText = ''
      if (Test-Path -LiteralPath $evDir) {
        $files = @(Get-ChildItem -LiteralPath $evDir -File | Sort-Object Name | ForEach-Object { $_.Name })
        $rel = $evDir
        if ($evDir.StartsWith($wbDir, [StringComparison]::OrdinalIgnoreCase)) { $rel = $evDir.Substring($wbDir.Length).TrimStart('\') }
        $shown = ($files | Select-Object -First 15) -join '; '
        if ($files.Count -gt 15) { $shown += " … (+$($files.Count - 15))" }
        $evText = if ($files.Count -gt 0) { "$rel`n$shown" } else { $rel }
      }

      $rows.Add([pscustomobject]@{
          TestId = $testId; Issue = $issue; MoTa = $desc; KetQua = $kq; ThoiGian = $dur; Loi = $errCell; Evidence = $evText
        })
    }
  }
}

if ($rows.Count -eq 0) { throw "results.json không có test nào (ngoài setup)." }

if ($DryRun) {
  $rows | Format-Table TestId, Issue, KetQua, ThoiGian -AutoSize | Out-String | Write-Output
  Write-Output "DryRun: không ghi Excel. $($rows.Count) dòng."
  return
}

# --- Kiểm file không bị khóa (đang mở trong Excel khác) ---
try {
  $fs = [System.IO.File]::Open($Workbook, 'Open', 'ReadWrite', 'None')
  $fs.Close()
} catch {
  throw "Workbook đang mở hoặc bị khóa: $Workbook. Đóng Excel rồi chạy lại."
}

if (-not $SheetName) { $SheetName = 'Playwright run ' + (Get-Date -Format 'yyyy-MM-dd') }

$xl = $null; $wb = $null
try {
  $xl = New-Object -ComObject Excel.Application
  $xl.Visible = $false
  $xl.DisplayAlerts = $false
  $wb = $xl.Workbooks.Open($Workbook, 0, $false)
  if ($wb.ReadOnly) { throw "Workbook mở ở chế độ ReadOnly (đang bị người khác mở?) – không ghi: $Workbook" }

  $names = @(); foreach ($s in $wb.Worksheets) { $names += $s.Name }
  if ($names -contains $SheetName) { $SheetName = ($SheetName + ' ' + (Get-Date -Format 'HHmm')) }
  if ($SheetName.Length -gt 31) { $SheetName = $SheetName.Substring(0, 31) }
  if ($names -contains $SheetName) { throw "Sheet '$SheetName' đã tồn tại." }

  $last = $wb.Worksheets.Item($wb.Worksheets.Count)
  $ws = $wb.Worksheets.Add([Type]::Missing, $last)
  $ws.Name = $SheetName

  $headers = @('Test ID', 'Issue', 'Mô tả', 'Kết quả', 'Thời gian', 'Lỗi', 'Evidence')
  $data = New-Object 'object[,]' ($rows.Count + 1), $headers.Count
  for ($c = 0; $c -lt $headers.Count; $c++) { $data[0, $c] = $headers[$c] }
  for ($i = 0; $i -lt $rows.Count; $i++) {
    $r = $rows[$i]
    $vals = @($r.TestId, $r.Issue, $r.MoTa, $r.KetQua, $r.ThoiGian, $r.Loi, $r.Evidence)
    for ($c = 0; $c -lt $vals.Count; $c++) { $data[($i + 1), $c] = [string]$vals[$c] }
  }
  $range = $ws.Range($ws.Cells.Item(1, 1), $ws.Cells.Item($rows.Count + 1, $headers.Count))
  $range.NumberFormat = '@'
  $range.Value2 = $data
  $range.WrapText = $true
  $range.VerticalAlignment = -4160   # xlTop
  $range.Borders.LineStyle = 1
  $hdr = $ws.Range($ws.Cells.Item(1, 1), $ws.Cells.Item(1, $headers.Count))
  $hdr.Font.Bold = $true
  $hdr.Interior.Color = 0xD9D9D9
  $widths = @(14, 14, 60, 16, 20, 70, 60)
  for ($c = 0; $c -lt $widths.Count; $c++) { $ws.Columns.Item($c + 1).ColumnWidth = $widths[$c] }
  [void]$hdr.AutoFilter()

  $wb.Save()
  Write-Output "Đã ghi $($rows.Count) dòng vào sheet '$SheetName' của $Workbook"
} finally {
  if ($wb) { $wb.Close($false) | Out-Null; [void][System.Runtime.InteropServices.Marshal]::ReleaseComObject($wb) }
  if ($xl) { $xl.Quit(); [void][System.Runtime.InteropServices.Marshal]::ReleaseComObject($xl) }
  [GC]::Collect(); [GC]::WaitForPendingFinalizers()
}
