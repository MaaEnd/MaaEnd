#Requires -Version 7.0

param(
    [ValidateSet("configure", "build", "quick", "regression", "manual", "character")]
    [string]$Task,
    [Alias("h", "?")]
    [switch]$Help,
    [switch]$All,
    [switch]$Debug,
    [switch]$RecognizeRegionUnavailable,
    [switch]$UseLocalExpected,
    [ValidateSet("win32", "adb")]
    [string]$Dataset,
    [ValidateSet("trade", "transfer", "port_storager", "valuables", "shipment", "credit_trade", "rewards", "single_roi", "character_sidebar", "character_switcher", "character_stationing", "dijiang_selection", "world")]
    [string]$GridType,
    [string]$Image,
    [ValidateSet("full", "left", "right", "split", "all")]
    [string]$Side = "full",
    [ValidateRange(1, 128)]
    [int]$Jobs,
    [string]$CMakePath,
    [string]$VsDevShellPath,
    [string]$Configuration = "RelWithDebInfo"
)

$ErrorActionPreference = "Stop"
$testRoot = $PSScriptRoot
$repoRoot = (Resolve-Path -LiteralPath (Join-Path $testRoot "../../../../..")).Path
$cppAlgoRoot = Join-Path $repoRoot "agent/cpp-algo"
$buildRoot = Join-Path $cppAlgoRoot "build"
$testBuildRoot = Join-Path $buildRoot "source/IconRecognition/test"
$mergedInputRoot = Join-Path $testBuildRoot "merged-input"
$datasetManifestPath = Join-Path $testRoot "dataset-manifest.psd1"
$localInputBase = Join-Path $testRoot "input"
$gridTypes = @(
    "trade",
    "transfer",
    "port_storager",
    "valuables",
    "shipment",
    "credit_trade",
    "rewards",
    "single_roi"
)

if (-not (Test-Path -LiteralPath $datasetManifestPath -PathType Leaf)) {
    throw "缺少 IconRecognition 数据集清单: $datasetManifestPath"
}
$datasetManifest = Import-PowerShellDataFile -LiteralPath $datasetManifestPath

function Show-Usage {
    @"
用法:
  ./run-tests.ps1 -Task configure
  ./run-tests.ps1 -Task build
  ./run-tests.ps1 -Task quick
  ./run-tests.ps1 -Task regression [-Jobs <1..128>]
  ./run-tests.ps1 -Task character [-Dataset <win32|adb>] [-GridType <type>] [-Image <相对路径>]
  ./run-tests.ps1 -Task manual -All -Dataset <win32|adb> [-UseLocalExpected] [-Side full|left|right|split|all] [-Jobs <1..128>] [-Debug] [-RecognizeRegionUnavailable]
  ./run-tests.ps1 -Task manual -GridType <type> -Dataset <win32|adb> [-Image <basename>] [-UseLocalExpected] [-Side full|left|right|split|all] [-Jobs <1..128>] [-Debug] [-RecognizeRegionUnavailable]
  ./run-tests.ps1 -Task manual -Image <basename> -Dataset <win32|adb> [-UseLocalExpected] [-Jobs <1..128>] [-Debug] [-RecognizeRegionUnavailable]
  ./run-tests.ps1 -Help|-h

网格类型:
  物品: trade, transfer, port_storager, valuables, shipment, credit_trade, rewards, single_roi
  干员: character_sidebar, character_switcher, character_stationing, dijiang_selection, world

Side 仅用于 transfer 和 port_storager；默认使用 full。
regression 在修改识别算法后本地运行，先对比两个格子开关粗筛的效果，再校验 Win32 和 ADB 正式集全部识别结果。
manual 只叠加 test/input/<Dataset>/ 中的本地图片；显式选择本地图片时必须同时指定 GridType。
character 使用 Testset 的 CharacterRecognition 数据集，全屏 ROI 并校验 expected.csv。
Jobs 的命令行参数优先于本机配置；未配置时使用 1。
"@
}

function Exit-NativeCommandFailure {
    param(
        [Parameter(Mandatory)] [string]$Message,
        [Parameter(Mandatory)] [int]$ExitCode
    )
    [Console]::Error.WriteLine("$Message，退出码: $ExitCode")
    exit $ExitCode
}

if ($Help -or $PSBoundParameters.Count -eq 0) {
    Show-Usage
    return
}

if (-not $Task) {
    Show-Usage
    throw "必须显式指定 -Task。"
}

$localConfigPath = Join-Path $testRoot "run-tests.local.psd1"
$localConfig = @{}
if (Test-Path -LiteralPath $localConfigPath -PathType Leaf) {
    $localConfig = Import-PowerShellDataFile -LiteralPath $localConfigPath
    $allowedKeys = @("CMakePath", "VsDevShellPath", "Jobs")
    $unknownKeys = @($localConfig.Keys | Where-Object { $_ -notin $allowedKeys })
    if ($unknownKeys.Count -gt 0) {
        throw "本地测试配置包含未知字段: $($unknownKeys -join ', ')"
    }
    foreach ($key in $localConfig.Keys) {
        if ($key -eq "Jobs") {
            if ($localConfig[$key] -isnot [int] -or $localConfig[$key] -lt 1 -or $localConfig[$key] -gt 128) {
                throw "本地测试配置 Jobs 必须是 1..128 的整数"
            }
            continue
        }
        if ($localConfig[$key] -isnot [string] -or [string]::IsNullOrWhiteSpace($localConfig[$key])) {
            throw "本地测试配置 $key 必须是非空字符串"
        }
    }
}

# 显式命令行参数优先，其次使用本机配置，最后回退到可移植默认值。
if (-not $PSBoundParameters.ContainsKey("CMakePath")) {
    $CMakePath = if ($localConfig.ContainsKey("CMakePath")) { $localConfig.CMakePath } else { "cmake" }
}
if (-not $PSBoundParameters.ContainsKey("VsDevShellPath")) {
    $VsDevShellPath = if ($localConfig.ContainsKey("VsDevShellPath")) { $localConfig.VsDevShellPath } else { "" }
}
if (-not $PSBoundParameters.ContainsKey("Jobs")) {
    $Jobs = if ($localConfig.ContainsKey("Jobs")) { $localConfig.Jobs } else { 1 }
}

if ([System.IO.Path]::IsPathRooted($CMakePath) -and -not (Test-Path -LiteralPath $CMakePath -PathType Leaf)) {
    throw "未找到 CMake: $CMakePath"
}
if ($VsDevShellPath -and -not (Test-Path -LiteralPath $VsDevShellPath -PathType Leaf)) {
    throw "未找到 Visual Studio Developer PowerShell: $VsDevShellPath"
}

if ($VsDevShellPath) {
    & $VsDevShellPath -Arch amd64 -HostArch amd64
}

function Invoke-CMake {
    param([string[]]$Arguments)
    & $CMakePath @Arguments
    $exitCode = $LASTEXITCODE
    if ($exitCode -ne 0) {
        Exit-NativeCommandFailure -Message "CMake 执行失败" -ExitCode $exitCode
    }
}

function Ensure-Configured {
    Invoke-CMake -Arguments @(
        "-S",
        $cppAlgoRoot,
        "-B",
        $buildRoot,
        "-DMAAEND_BUILD_ICON_RECOGNITION_TESTS=ON"
    )
}

function Build-Targets {
    param([string[]]$Targets)
    Ensure-Configured
    $arguments = @("--build", $buildRoot, "--config", $Configuration, "--parallel", $Jobs, "--target") + $Targets
    Invoke-CMake -Arguments $arguments
}

function Copy-InputTree {
    param(
        [Parameter(Mandatory)] [string]$SourceRoot,
        [Parameter(Mandatory)] [string]$DestinationRoot,
        [switch]$PreferLocalConflicts,
        [switch]$MarkAsLocal
    )
    if (-not (Test-Path -LiteralPath $SourceRoot -PathType Container)) {
        return
    }
    $overwritten = [System.Collections.Generic.List[string]]::new()
    foreach ($file in Get-ChildItem -LiteralPath $SourceRoot -Recurse -File) {
        # MarkAsLocal 下由 PNG 统一复制同 stem JSON，确保两者始终使用相同的 .localN。
        if ($MarkAsLocal -and $file.Extension -ieq ".json") {
            $sourceImage = [System.IO.Path]::ChangeExtension($file.FullName, ".png")
            if (Test-Path -LiteralPath $sourceImage -PathType Leaf) {
                continue
            }
        }
        $relative = [System.IO.Path]::GetRelativePath($SourceRoot, $file.FullName)
        # expected.csv 是独立校验基线，只能通过显式 --expected 参数选择，不能混入图片输入树。
        if ($relative -eq "expected.csv") {
            continue
        }
        $destination = Join-Path $DestinationRoot $relative
        $destinationDirectory = Split-Path -Parent $destination
        New-Item -ItemType Directory -Path $destinationDirectory -Force | Out-Null
        if ($MarkAsLocal) {
            $base = [System.IO.Path]::GetFileNameWithoutExtension($destination)
            $extension = [System.IO.Path]::GetExtension($destination)
            $directory = Split-Path -Parent $destination
            $sourceSidecar = if ($file.Extension -ieq ".png") {
                [System.IO.Path]::ChangeExtension($file.FullName, ".json")
            }
            else {
                $null
            }
            $hasSourceSidecar = $null -ne $sourceSidecar -and (Test-Path -LiteralPath $sourceSidecar -PathType Leaf)
            $suffix = 1
            do {
                $candidate = Join-Path $directory "$base.local$suffix$extension"
                $candidateSidecar = [System.IO.Path]::ChangeExtension($candidate, ".json")
                $suffix++
            } while (
                (Test-Path -LiteralPath $candidate -PathType Leaf) -or
                ($hasSourceSidecar -and (Test-Path -LiteralPath $candidateSidecar -PathType Leaf))
            )
            $destination = $candidate
        }
        elseif (Test-Path -LiteralPath $destination -PathType Leaf) {
            if ($PreferLocalConflicts) {
                $overwritten.Add($relative)
            }
            else {
                $base = [System.IO.Path]::GetFileNameWithoutExtension($destination)
                $extension = [System.IO.Path]::GetExtension($destination)
                $directory = Split-Path -Parent $destination
                $suffix = 1
                do {
                    $candidate = Join-Path $directory "$base.local$suffix$extension"
                    $suffix++
                } while (Test-Path -LiteralPath $candidate -PathType Leaf)
                $destination = $candidate
            }
        }
        Copy-Item -LiteralPath $file.FullName -Destination $destination -Force
        if ($MarkAsLocal -and $hasSourceSidecar) {
            Copy-Item -LiteralPath $sourceSidecar -Destination $candidateSidecar -Force
        }
    }
    if ($overwritten.Count -gt 0) {
        $examples = @($overwritten | Select-Object -First 5) -join ", "
        $suffix = if ($overwritten.Count -gt 5) { " 等" } else { "" }
        Write-Warning "本地测试素材覆盖了 $($overwritten.Count) 个数据集同名文件: $examples$suffix"
    }
}

function Resolve-DatasetPaths {
    param([Parameter(Mandatory)] [ValidateSet("win32", "adb")] [string]$Name)
    if (-not $datasetManifest.ContainsKey($Name)) {
        throw "数据集清单中缺少 IconRecognition 数据集: $Name"
    }
    $config = $datasetManifest[$Name]
    $root = Join-Path $repoRoot $config.Root
    return @{
        Name          = $Name
        Root          = $root
        ExpectedPath  = Join-Path $root "expected.csv"
        RoisPath      = Join-Path $root "rois.json"
        QuickFixtures = $config.QuickFixtures
    }
}

function Prepare-DatasetInput {
    param([Parameter(Mandatory)] [ValidateSet("win32", "adb")] [string]$Name)
    $paths = Resolve-DatasetPaths -Name $Name
    foreach ($path in @($paths.Root, $paths.ExpectedPath, $paths.RoisPath)) {
        if (-not (Test-Path -LiteralPath $path)) {
            throw "缺少 ${Name} IconRecognition 数据集资源: $path"
        }
    }
    Remove-Item -LiteralPath $mergedInputRoot -Recurse -Force -ErrorAction SilentlyContinue
    New-Item -ItemType Directory -Path $mergedInputRoot -Force | Out-Null
    Copy-InputTree -SourceRoot $paths.Root -DestinationRoot $mergedInputRoot
    return $paths
}

function Copy-LocalInputTrees {
    param([switch]$PreferLocalConflicts)
    if (-not (Test-Path -LiteralPath $localInputRoot -PathType Container)) {
        return
    }
    foreach ($gridType in $gridTypes) {
        Copy-InputTree `
            -SourceRoot (Join-Path $localInputRoot $gridType) `
            -DestinationRoot (Join-Path $mergedInputRoot $gridType) `
            -PreferLocalConflicts:$PreferLocalConflicts `
            -MarkAsLocal:$(-not $PreferLocalConflicts)
    }
}

function Prepare-ManualInput {
    param(
        [Parameter(Mandatory)] [ValidateSet("win32", "adb")] [string]$Name,
        [switch]$PreferLocalConflicts
    )
    $paths = Prepare-DatasetInput -Name $Name
    Copy-LocalInputTrees -PreferLocalConflicts:$PreferLocalConflicts
    return $paths
}

function Test-LocalImageSelection {
    param(
        [Parameter(Mandatory)] [string]$ImageName,
        [string]$SelectedGridType
    )
    $selectedGridTypes = if ($SelectedGridType) { @($SelectedGridType) } else { $gridTypes }
    foreach ($gridType in $selectedGridTypes) {
        $localGridRoot = Join-Path $localInputRoot $gridType
        if (-not (Test-Path -LiteralPath $localGridRoot -PathType Container)) {
            continue
        }
        $match = Get-ChildItem -LiteralPath $localGridRoot -Recurse -File | Where-Object { $_.Name -eq $ImageName } | Select-Object -First 1
        if ($null -ne $match) {
            return $true
        }
    }
    return $false
}

function Prepare-QuickDatasetInput {
    param([Parameter(Mandatory)] [ValidateSet("win32", "adb")] [string]$Name)
    $paths = Resolve-DatasetPaths -Name $Name
    foreach ($path in @($paths.Root, $paths.ExpectedPath, $paths.RoisPath)) {
        if (-not (Test-Path -LiteralPath $path)) {
            throw "缺少 ${Name} IconRecognition 数据集资源: $path"
        }
    }

    Remove-Item -LiteralPath $mergedInputRoot -Recurse -Force -ErrorAction SilentlyContinue
    New-Item -ItemType Directory -Path $mergedInputRoot -Force | Out-Null
    foreach ($gridType in $gridTypes) {
        foreach ($fixture in @($paths.QuickFixtures[$gridType])) {
            $source = Join-Path $paths.Root $fixture
            if (-not (Test-Path -LiteralPath $source -PathType Leaf)) {
                throw "quick 图片不存在: ${Name}/$fixture"
            }
            $destination = Join-Path $mergedInputRoot $fixture
            New-Item -ItemType Directory -Path (Split-Path -Parent $destination) -Force | Out-Null
            Copy-Item -LiteralPath $source -Destination $destination -Force

            # 部分截图使用同名 JSON 覆盖默认 ROI 或参数，quick 子集必须一并保留。
            $sidecarSource = [System.IO.Path]::ChangeExtension($source, ".json")
            if (Test-Path -LiteralPath $sidecarSource -PathType Leaf) {
                Copy-Item -LiteralPath $sidecarSource -Destination ([System.IO.Path]::ChangeExtension($destination, ".json")) -Force
            }
        }
    }
    return $paths
}

function Resolve-ExpectedResultsPath {
    param(
        [Parameter(Mandatory)] [hashtable]$DatasetPaths,
        [switch]$UseLocal
    )
    if ($UseLocal) {
        if (Test-Path -LiteralPath $localExpectedPath -PathType Leaf) {
            return $localExpectedPath
        }
        throw "显式请求了本地 expected.csv，但文件不存在: $localExpectedPath"
    }
    if (Test-Path -LiteralPath $DatasetPaths.ExpectedPath -PathType Leaf) {
        return $DatasetPaths.ExpectedPath
    }
    throw "缺少 IconRecognition expected 结果: $($DatasetPaths.ExpectedPath)"
}

function Invoke-ItemDataset {
    param([Parameter(Mandatory)] [hashtable]$DatasetPaths)
    & (Find-TestExecutable -Name "icon-recognition-manual-runner") `
        --all `
        --jobs $Jobs `
        --dataset $DatasetPaths.Name `
        --recognize-region-unavailable `
        --expected $DatasetPaths.ExpectedPath `
        --rois $DatasetPaths.RoisPath
    $exitCode = $LASTEXITCODE
    if ($exitCode -ne 0) {
        Exit-NativeCommandFailure -Message "$Task 物品数据集回归失败: $($DatasetPaths.Name)" -ExitCode $exitCode
    }
}

function Find-TestExecutable {
    param([string]$Name)
    $executable = Get-ChildItem -LiteralPath $buildRoot -Recurse -Filter "$Name.exe" |
        Sort-Object LastWriteTime -Descending |
        Select-Object -First 1
    if ($null -eq $executable) {
        throw "未找到测试程序: $Name.exe"
    }
    return $executable.FullName
}

function Set-TestRuntimePath {
    $runtimeDirectories = @(
        (Join-Path $repoRoot "deps/bin"),
        (Join-Path $repoRoot "agent/cpp-algo/MaaUtils/MaaDeps/vcpkg/installed/maa-x64-windows/bin"),
        (Join-Path $repoRoot "agent/cpp-algo/build/bin/RelWithDebInfo")
    ) | Where-Object { Test-Path -LiteralPath $_ }
    $env:PATH = ($runtimeDirectories -join ";") + ";" + $env:PATH
}

function Invoke-CharacterDataset {
    param([string]$Name, [switch]$Quick)
    $config = $datasetManifest[$Name]
    $inputPath = Join-Path $repoRoot $config.CharacterRoot
    $expectedPath = Join-Path $inputPath 'expected.csv'
    $expected = Import-Csv -LiteralPath $expectedPath -Encoding UTF8 | Group-Object image -AsHashTable -AsString
    $images = @()
    if ($Quick) {
        $images = @($config.CharacterQuickFixtures.Values | ForEach-Object { $_ })
    }
    else {
        $images = @(Get-ChildItem -LiteralPath $inputPath -Recurse -File -Filter '*.png' | ForEach-Object {
            [IO.Path]::GetRelativePath($inputPath, $_.FullName).Replace('\', '/')
        } | Where-Object {
            (-not $GridType -or $_.StartsWith("$GridType/", [StringComparison]::Ordinal)) -and
            (-not $Image -or $_ -eq $Image.Replace('\', '/') -or ($GridType -and (Split-Path $_ -Leaf) -eq $Image))
        })
        if (-not $GridType -and -not $Image) {
            if (Compare-Object @($expected.Keys) $images -CaseSensitive) {
                throw "干员数据集图片与 expected.csv 不一致: $Name"
            }
        }
    }
    if ($images.Count -eq 0) { throw "未选择任何干员测试图片: $Name" }
    $outputPath = Join-Path $testRoot "output/$(Get-Date -Format 'yyyyMMdd-HHmmss-fff')-$Name-character"
    $arguments = @((Join-Path $repoRoot 'assets/data/IconRecognition'), $inputPath, $outputPath, $Name) + $images
    & (Find-TestExecutable -Name 'character-runner') @arguments
    if ($LASTEXITCODE -ne 0) {
        Exit-NativeCommandFailure -Message '干员识别运行失败' -ExitCode $LASTEXITCODE
    }
    $report = Get-Content -LiteralPath (Join-Path $outputPath 'report.json') -Raw -Encoding UTF8 | ConvertFrom-Json -AsHashtable
    $cases = @($report.cases)
    if ($cases.Count -ne $images.Count -or (Compare-Object $images @($cases.image) -CaseSensitive)) {
        throw "干员测试报告缺少选定图片: $Name"
    }
    # 每张图按干员 ID 计数，严格校验多识别、漏识别及错误识别。
    $failures = 0
    foreach ($case in $cases) {
        $detail = Get-Content -LiteralPath (Join-Path $outputPath $case.detail) -Raw -Encoding UTF8 | ConvertFrom-Json -AsHashtable
        $expectedRows = @($expected[$case.image])
        $expectedCounts = @($expectedRows | ForEach-Object { "$($_.char_id)|$($_.count)" } | Sort-Object)
        $actualCounts = @($detail.matches | Group-Object char_id | ForEach-Object { "$($_.Name)|$($_.Count)" } | Sort-Object)
        if ($actualCounts.Count -eq 0) { $actualCounts = @('|0') }
        if (-not $expected.ContainsKey($case.image) -or ($expectedCounts -join "`n") -cne ($actualCounts -join "`n")) {
            Write-Warning "$Name/$($case.image): 预期 [$($expectedCounts -join ', ')]，实际 [$($actualCounts -join ', ')]"
            $failures++
        }
    }
    Write-Host "干员识别 $Name`: $($cases.Count) 张，$failures 张不一致，报告 $outputPath"
    if ($failures -gt 0) { throw "干员识别回归失败: $Name ($failures 张)" }
}

# 本地素材按控制器分目录，避免 Win32 截图被套用 ADB 的 ROI 与网格比例。
$localInputRoot = if ($Dataset) { Join-Path $localInputBase $Dataset } else { $null }
$localExpectedPath = if ($Dataset) { Join-Path $localInputRoot "expected.csv" } else { $null }

Set-Location -LiteralPath $repoRoot
switch ($Task) {
    "configure" {
        Ensure-Configured
    }
    "build" {
        Build-Targets -Targets @("icon-recognition-tests")
    }
    "quick" {
        if ($UseLocalExpected) {
            throw "quick 固定校验 Win32/ADB 子模块基线，不支持 -UseLocalExpected。"
        }
        & (Join-Path $testRoot "test_dataset_manifest.ps1")
        Build-Targets -Targets @("icon-recognition-tests")
        Set-TestRuntimePath
        foreach ($name in @(
            "icon-recognition-types-tests",
            "icon-recognition-manual-cli-tests",
            "icon-recognition-small-tests",
            "icon-recognition-custom-tests",
            "icon-recognition-debug-tests",
            "icon-recognition-expected-tests"
        )) {
            & (Find-TestExecutable -Name $name)
            $exitCode = $LASTEXITCODE
            if ($exitCode -ne 0) {
                Exit-NativeCommandFailure -Message "$name 执行失败" -ExitCode $exitCode
            }
        }
        foreach ($datasetName in @("win32", "adb")) {
            $datasetPaths = Prepare-QuickDatasetInput -Name $datasetName
            Invoke-ItemDataset -DatasetPaths $datasetPaths
            Invoke-CharacterDataset -Name $datasetName -Quick
        }
    }
    "regression" {
        if ($UseLocalExpected -or $All -or $Dataset -or $GridType -or $Image -or $PSBoundParameters.ContainsKey('Side')) {
            throw 'regression 固定校验 Win32 和 ADB 的完整正式集，不接受本地标注或选图参数。'
        }
        Build-Targets -Targets @('icon-recognition-small-tests', 'icon-recognition-manual-runner', 'character-runner')
        Set-TestRuntimePath
        & (Find-TestExecutable -Name 'icon-recognition-small-tests') --prefilter
        if ($LASTEXITCODE -ne 0) {
            Exit-NativeCommandFailure -Message '粗筛对照测试失败' -ExitCode $LASTEXITCODE
        }
        foreach ($datasetName in 'win32', 'adb') {
            $paths = Prepare-DatasetInput -Name $datasetName
            # 同一张图可标注多种物品，按图片统计缺失数。
            $expectedImages = @(Import-Csv -LiteralPath $paths.ExpectedPath -Encoding UTF8 | Select-Object -ExpandProperty image -Unique)
            $missing = @($expectedImages | Where-Object { -not (Test-Path -LiteralPath (Join-Path $mergedInputRoot $_) -PathType Leaf) })
            if ($missing.Count) {
                Write-Warning "${datasetName} 跳过缺失的物品截图：$($missing -join '、')"
            }
            Invoke-ItemDataset -DatasetPaths $paths
            Write-Host "物品识别 ${datasetName}：$($expectedImages.Count - $missing.Count) 张通过，$($missing.Count) 张缺失"
            Invoke-CharacterDataset -Name $datasetName
        }
    }
    "character" {
        Build-Targets -Targets @('character-runner')
        Set-TestRuntimePath
        $datasets = if ($Dataset) { @($Dataset) } else { @('win32', 'adb') }
        foreach ($datasetName in $datasets) {
            Invoke-CharacterDataset -Name $datasetName
        }
    }
    "manual" {
        if ($GridType -and $GridType -notin $gridTypes) { throw "物品识别不支持网格类型: $GridType" }
        if (-not $Dataset) {
            throw "manual 任务必须显式指定 -Dataset win32 或 -Dataset adb。"
        }
        if ($All -and ($GridType -or $Image)) {
            Show-Usage
            throw "-All 不能与 -GridType 或 -Image 同时使用。"
        }
        if (-not $All -and -not $GridType -and -not $Image) {
            Show-Usage
            throw "manual 任务必须指定 -All、-GridType 或 -Image。"
        }
        $usesLocalImage = $PSBoundParameters.ContainsKey("Image") -and `
            (Test-LocalImageSelection -ImageName $Image -SelectedGridType $GridType)
        if ($usesLocalImage -and -not $GridType) {
            throw "显式选择 test/input 中的本地图片时必须同时指定 -GridType。"
        }
        $datasetPaths = Prepare-ManualInput -Name $Dataset -PreferLocalConflicts:($usesLocalImage -or $UseLocalExpected)
        if ($usesLocalImage) {
            Write-Warning "显式 -Image 命中本地 input 素材，本次优先使用本地同名图片: $Image"
        }
        Build-Targets -Targets @("icon-recognition-manual-runner")
        Set-TestRuntimePath
        $arguments = @()
        if ($All) {
            $arguments += "--all"
        }
        else {
            if ($GridType) {
                $arguments += @("--grid-type", $GridType)
            }
            if ($Image) {
                $arguments += @("--image", $Image)
            }
        }
        if ($PSBoundParameters.ContainsKey("Side")) {
            $arguments += @("--side", $Side)
        }
        $arguments += @("--jobs", $Jobs)
        $arguments += @("--dataset", $Dataset)
        if ($PSBoundParameters.ContainsKey("Debug")) {
            $arguments += "--debug"
        }
        if ($PSBoundParameters.ContainsKey("RecognizeRegionUnavailable")) {
            $arguments += "--recognize-region-unavailable"
        }
        $arguments += @("--rois", $datasetPaths.RoisPath)
        if ($Side -eq "full") {
            if ($UseLocalExpected -or -not $usesLocalImage) {
                $arguments += @(
                    "--expected",
                    (Resolve-ExpectedResultsPath -DatasetPaths $datasetPaths -UseLocal:$UseLocalExpected)
                )
            }
            else {
                Write-Warning "显式本地图片未启用 expected 校验，本次仅作人工审核: $Image"
            }
        }
        else {
            Write-Warning "expected.csv 仅维护 full 基线，显式分侧运行仅作人工审计: $Side"
        }
        & (Find-TestExecutable -Name "icon-recognition-manual-runner") @arguments
        $exitCode = $LASTEXITCODE
        if ($exitCode -ne 0) {
            Exit-NativeCommandFailure -Message "icon-recognition-manual-runner 执行失败" -ExitCode $exitCode
        }
    }
}
