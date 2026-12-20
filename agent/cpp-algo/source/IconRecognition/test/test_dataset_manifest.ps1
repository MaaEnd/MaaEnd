#Requires -Version 7.0

$ErrorActionPreference = "Stop"

$testRoot = $PSScriptRoot
$repoRoot = (Resolve-Path -LiteralPath (Join-Path $testRoot "../../../../..")).Path
$manifestPath = Join-Path $testRoot "dataset-manifest.psd1"
$requiredDatasets = @("win32", "adb")
$requiredGridTypes = @(
    "trade",
    "transfer",
    "port_storager",
    "valuables",
    "shipment",
    "credit_trade",
    "rewards",
    "single_roi"
)

if (-not (Test-Path -LiteralPath $manifestPath -PathType Leaf)) {
    throw "缺少 IconRecognition 数据集清单: $manifestPath"
}

$manifest = Import-PowerShellDataFile -LiteralPath $manifestPath
$unknownDatasets = @($manifest.Keys | Where-Object { $_ -notin $requiredDatasets })
if ($unknownDatasets.Count -gt 0) {
    throw "未知的 IconRecognition 数据集: $($unknownDatasets -join ', ')"
}

foreach ($dataset in $requiredDatasets) {
    if (-not $manifest.ContainsKey($dataset)) {
        throw "缺少 IconRecognition 数据集: $dataset"
    }
    $config = $manifest[$dataset]
    if ($config.Keys.Count -ne 4 -or -not $config.ContainsKey("Root") -or -not $config.ContainsKey("QuickFixtures") -or -not $config.ContainsKey("CharacterRoot") -or -not $config.ContainsKey("CharacterQuickFixtures")) {
        throw "IconRecognition 数据集必须定义 Root、QuickFixtures、CharacterRoot 和 CharacterQuickFixtures: $dataset"
    }
    $root = Join-Path $repoRoot $config.Root
    $expectedPath = Join-Path $root "expected.csv"
    $roisPath = Join-Path $root "rois.json"
    foreach ($path in @($root, $expectedPath, $roisPath)) {
        if (-not (Test-Path -LiteralPath $path)) {
            throw "缺少 IconRecognition 数据集路径: $path"
        }
    }

    $quickFixtures = $config.QuickFixtures
    $unknownGridTypes = @($quickFixtures.Keys | Where-Object { $_ -notin $requiredGridTypes })
    if ($unknownGridTypes.Count -gt 0) {
        throw "${dataset} 数据集中存在未知的 quick 网格类型: $($unknownGridTypes -join ', ')"
    }
    $missingGridTypes = @($requiredGridTypes | Where-Object { -not $quickFixtures.ContainsKey($_) })
    if ($missingGridTypes.Count -gt 0) {
        throw "${dataset} 数据集中缺少 quick 网格类型: $($missingGridTypes -join ', ')"
    }

    $expected = @(Import-Csv -LiteralPath $expectedPath -Encoding UTF8)
    $rois = Get-Content -LiteralPath $roisPath -Raw -Encoding UTF8 | ConvertFrom-Json -AsHashtable
    foreach ($gridType in $requiredGridTypes) {
        $fixtures = @($quickFixtures[$gridType])
        if ($fixtures.Count -eq 0) {
            throw "quick 测试图片列表为空: ${dataset}/${gridType}"
        }
        if ($gridType -ne "single_roi" -and -not $rois.ContainsKey($gridType)) {
            throw "缺少 ROI: ${dataset}/${gridType}"
        }
        foreach ($fixture in $fixtures) {
            if (-not $fixture.StartsWith("$gridType/", [System.StringComparison]::Ordinal)) {
                throw "quick 测试图片的网格类型错误: ${dataset}/${fixture}"
            }
            if (-not (Test-Path -LiteralPath (Join-Path $root $fixture) -PathType Leaf)) {
                throw "缺少 quick 测试图片: ${dataset}/${fixture}"
            }
            $expectedRows = @($expected | Where-Object { $_.image -eq $fixture })
            $expectedCount = ($expectedRows | Measure-Object -Property count -Sum).Sum
            if ($expectedRows.Count -eq 0 -or $expectedCount -le 0) {
                throw "quick 测试图片没有正数的预期命中数量: ${dataset}/${fixture}"
            }
        }
    }
    $characterRoot = Join-Path $repoRoot $config.CharacterRoot
    $characterExpected = @(Import-Csv -LiteralPath (Join-Path $characterRoot 'expected.csv') -Encoding UTF8)
    $characterGridTypes = @('character_sidebar', 'character_switcher', 'character_stationing', 'dijiang_selection', 'world')
    if (Compare-Object $characterGridTypes @($config.CharacterQuickFixtures.Keys)) {
        throw "干员 quick 网格类型不完整: $dataset"
    }
    foreach ($gridType in $characterGridTypes) {
        $fixtures = @($config.CharacterQuickFixtures[$gridType])
        if ($fixtures.Count -eq 0) { throw "缺少干员 quick 样本: $dataset/$gridType" }
        foreach ($fixture in $fixtures) {
            if (-not $fixture.StartsWith("$gridType/", [StringComparison]::Ordinal) -or
                -not (Test-Path -LiteralPath (Join-Path $characterRoot $fixture) -PathType Leaf)) {
                throw "干员 quick 样本路径无效: $dataset/$fixture"
            }
            $rows = @($characterExpected | Where-Object { $_.image -ceq $fixture })
            if ($rows.Count -eq 0 -or ($rows | Measure-Object count -Sum).Sum -le 0) {
                throw "干员 quick 样本缺少正数预期结果: $dataset/$fixture"
            }
        }
    }

}

Write-Output "IconRecognition 数据集清单测试通过"
