param([Parameter(Mandatory)][ValidateSet('install', 'uninstall')][string]$Action)
$ErrorActionPreference = 'Stop'
$record = Join-Path $PSScriptRoot 'owner.json'
if (Test-Path -LiteralPath $record) {
    $owner = Get-Content -LiteralPath $record -Raw | ConvertFrom-Json
} else {
    # UAC may run this installer as another administrator. Ask Windows for the
    # ordinary user in the session that started setup, including Remote Desktop.
    Add-Type @'
using System;
using System.Runtime.InteropServices;
public static class SkaletSession {
    [DllImport("wtsapi32.dll", CharSet = CharSet.Unicode, ExactSpelling = true, SetLastError = true)]
    static extern bool WTSQuerySessionInformationW(IntPtr server, int session, int field, out IntPtr data, out int bytes);
    [DllImport("wtsapi32.dll")]
    static extern void WTSFreeMemory(IntPtr data);
    public static string Field(int field) {
        IntPtr data; int bytes;
        if (!WTSQuerySessionInformationW(IntPtr.Zero, -1, field, out data, out bytes))
            throw new System.ComponentModel.Win32Exception(Marshal.GetLastWin32Error());
        try { return Marshal.PtrToStringUni(data); }
        finally { WTSFreeMemory(data); }
    }
}
'@
    $user = [SkaletSession]::Field(5)
    $domain = [SkaletSession]::Field(7)
    if (-not $user) { throw 'Open this installer while signed in as the workspace owner.' }
    $name = if ($domain) { "$domain\$user" } else { $user }
    $sid = ([System.Security.Principal.NTAccount]::new($name)).Translate([System.Security.Principal.SecurityIdentifier]).Value
    $folders = Get-Item -LiteralPath "Registry::HKEY_USERS\$sid\Software\Microsoft\Windows\CurrentVersion\Explorer\Shell Folders"
    $local = $folders.GetValue('Local AppData', $null, [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames)
    if (-not $local -or $local -notmatch '^[A-Za-z]:\\') { throw 'Cannot find Local AppData for the workspace owner.' }
    $owner = [PSCustomObject]@{ name = $name; local = $local }
}
$arguments = @('system', $Action, '--owner', $owner.name, '--owner-local', $owner.local, '--keep-log')
& (Join-Path $PSScriptRoot 'skalet.exe') @arguments
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
if ($Action -eq 'install') {
    $owner | ConvertTo-Json | Set-Content -LiteralPath "$record.new" -Encoding UTF8
    Move-Item -LiteralPath "$record.new" -Destination $record -Force
}
