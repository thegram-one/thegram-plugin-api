$ErrorActionPreference = 'Stop'

function Install-Thegram {
    $origin = if ($env:THEGRAM_UPDATES) { $env:THEGRAM_UPDATES } else { 'https://ota.thegram.one' }
    $machine = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
    $arch = switch ($machine) {
        'ARM64' { 'arm64' }
        'AMD64' { 'amd64' }
        default { throw "thegram: no program for $machine" }
    }
    $base = if ($env:THEGRAM_HOME) { $env:THEGRAM_HOME } else { Join-Path $env:USERPROFILE '.thegram' }
    $bin = Join-Path $base 'bin'
    New-Item -ItemType Directory -Force -Path $bin | Out-Null
    $program = Join-Path $bin ('.install-' + [guid]::NewGuid().ToString('N') + '.exe')
    $ProgressPreference = 'SilentlyContinue'
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
    try {
        Invoke-WebRequest -UseBasicParsing -Uri "$origin/cli/windows-$arch/thegram" -OutFile $program
        & $program setup @args
    } finally {
        Remove-Item -Force -ErrorAction SilentlyContinue -LiteralPath $program
    }
}

Install-Thegram @args
