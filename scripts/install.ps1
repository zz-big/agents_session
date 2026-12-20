& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    $repo = '__REPO__'
    $version = if ($env:ASX_VERSION) { $env:ASX_VERSION } else { '__VERSION__' }
    $base = if ($env:ASX_DOWNLOAD) { $env:ASX_DOWNLOAD } else { "https://github.com/$repo/releases/download/v$version" }
    if ($version -like '_*_') { throw 'asx install: run the install.ps1 attached to a release' }
    if (-not [Environment]::Is64BitOperatingSystem) { throw 'asx install: asx needs 64-bit Windows' }

    $name = "asx-$version-windows-amd64.zip"
    $dir = Join-Path $env:LOCALAPPDATA 'Programs\asx'
    $running = Get-Process -Name 'asx-app', 'asx' -ErrorAction SilentlyContinue | Where-Object { $_.Path -and $_.Path.StartsWith("$dir\", [StringComparison]::OrdinalIgnoreCase) }
    if ($running) { throw 'asx install: asx is running; quit it from the tray and stop any asx command first' }

    $tmp = Join-Path ([IO.Path]::GetTempPath()) ('asx-install-' + [Guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $tmp | Out-Null
    try {
        $zip = Join-Path $tmp $name
        Invoke-WebRequest -UseBasicParsing -Uri "$base/$name" -OutFile $zip
        Invoke-WebRequest -UseBasicParsing -Uri "$base/$name.sha256" -OutFile "$zip.sha256"
        $expected = ((Get-Content -LiteralPath "$zip.sha256" -Raw).Trim() -split '\s+')[0].ToLowerInvariant()
        $actual = (Get-FileHash -Algorithm SHA256 -LiteralPath $zip).Hash.ToLowerInvariant()
        if ($actual -ne $expected) { throw "asx install: checksum mismatch for $name" }

        $staged = Join-Path $tmp 'asx'
        Expand-Archive -LiteralPath $zip -DestinationPath $staged
        New-Item -ItemType Directory -Force -Path (Split-Path $dir) | Out-Null
        $old = "$dir.old"
        if (Test-Path -LiteralPath $old) { Remove-Item -LiteralPath $old -Recurse -Force }
        if (Test-Path -LiteralPath $dir) {
            try { Move-Item -LiteralPath $dir -Destination $old } catch { throw "asx install: $dir is in use; close asx and any asx command, then try again" }
        }
        Move-Item -LiteralPath $staged -Destination $dir
        if (Test-Path -LiteralPath $old) { Remove-Item -LiteralPath $old -Recurse -Force -ErrorAction SilentlyContinue }

        $shell = New-Object -ComObject WScript.Shell
        $link = $shell.CreateShortcut((Join-Path ([Environment]::GetFolderPath('Programs')) 'asx.lnk'))
        $link.TargetPath = Join-Path $dir 'asx-app.exe'
        $link.WorkingDirectory = $dir
        $link.Save()

        $bin = Join-Path $HOME '.local\bin'
        $envKey = Get-Item -LiteralPath 'HKCU:\Environment'
        $path = $envKey.GetValue('Path', '', 'DoNotExpandEnvironmentNames')
        $entries = @($path -split ';' | ForEach-Object { [Environment]::ExpandEnvironmentVariables($_).TrimEnd('\') })
        if ($entries -notcontains $bin.TrimEnd('\')) {
            Set-ItemProperty -LiteralPath 'HKCU:\Environment' -Name 'Path' -Type ExpandString -Value ((@($path, $bin) | Where-Object { $_ }) -join ';')
            [Environment]::SetEnvironmentVariable('ASX_INSTALL_PATH_REFRESH', $null, 'User')
            Write-Output "added $bin to your user PATH; open a new terminal to use the asx command"
        }
        Write-Output "installed asx $version to $dir"
        Write-Output 'next: open asx from the Start menu, choose project folders and install the skill from Settings; the asx command is copied to ~\.local\bin each time the app opens'
    } finally {
        Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
    }
}
