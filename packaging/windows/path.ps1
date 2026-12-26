param([string]$Action, [string]$Dir)
$ErrorActionPreference = 'Stop'
try {
    $key = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Environment')
    $raw = [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames
    $old = [string]$key.GetValue('Path', '', $raw)
    $target = $Dir.TrimEnd('\')
    $parts = @($old -split ';' | Where-Object { $_ })
    $others = @($parts | Where-Object { $_.TrimEnd('\') -ne $target })

    if ($Action -eq 'add') {
        if ($others.Count -ne $parts.Count) { exit 0 }  # already there
        $new = ($parts + $Dir) -join ';'
    } elseif ($Action -eq 'remove') {
        if ($others.Count -eq $parts.Count) { exit 0 }  # nothing to remove
        $new = $others -join ';'
    } else {
        exit 1
    }
    $key.SetValue('Path', $new, [Microsoft.Win32.RegistryValueKind]::ExpandString)
    exit 0
} catch {
    exit 1
}
