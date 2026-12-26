[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][string]$ShortcutPath,
    [string]$AppID = 'IDIOS.Desktop',
    [string]$DisplayName = 'IDIOS',
    [string]$IconPath = ''
)

$ErrorActionPreference = 'Stop'
if (-not (Test-Path -LiteralPath $ShortcutPath -PathType Leaf)) {
    throw "Toast notification shortcut was not found: $ShortcutPath"
}

$source = @'
using System;
using System.Runtime.InteropServices;

public static class IdiosShortcutIdentity
{
    [StructLayout(LayoutKind.Sequential, Pack = 4)]
    private struct PROPERTYKEY
    {
        public Guid fmtid;
        public uint pid;
    }

    [StructLayout(LayoutKind.Explicit, Size = 16)]
    private struct PROPVARIANT
    {
        [FieldOffset(0)] public ushort vt;
        [FieldOffset(8)] public IntPtr pwszVal;
    }

    [ComImport, Guid("886D8EEB-8CF2-4446-8D02-CDBA1DBDCF99")]
    [InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    private interface IPropertyStore
    {
        [PreserveSig] int GetCount(out uint count);
        [PreserveSig] int GetAt(uint index, out PROPERTYKEY key);
        [PreserveSig] int GetValue(ref PROPERTYKEY key, out PROPVARIANT value);
        [PreserveSig] int SetValue(ref PROPERTYKEY key, ref PROPVARIANT value);
        [PreserveSig] int Commit();
    }

    [DllImport("shell32.dll", CharSet = CharSet.Unicode, PreserveSig = true)]
    private static extern int SHGetPropertyStoreFromParsingName(
        string path, IntPtr bindContext, uint flags, ref Guid interfaceId,
        out IPropertyStore propertyStore);

    public static void SetAppId(string shortcutPath, string appId)
    {
        var iid = new Guid("886D8EEB-8CF2-4446-8D02-CDBA1DBDCF99");
        IPropertyStore store;
        int hr = SHGetPropertyStoreFromParsingName(shortcutPath, IntPtr.Zero, 0x2, ref iid, out store);
        Marshal.ThrowExceptionForHR(hr);

        IntPtr text = Marshal.StringToCoTaskMemUni(appId);
        try
        {
            var key = new PROPERTYKEY {
                fmtid = new Guid("9F4C2855-9F79-4B39-A8D0-E1D42DE1D5F3"),
                pid = 5
            };
            var value = new PROPVARIANT { vt = 31, pwszVal = text };
            Marshal.ThrowExceptionForHR(store.SetValue(ref key, ref value));
            Marshal.ThrowExceptionForHR(store.Commit());
        }
        finally
        {
            Marshal.FreeCoTaskMem(text);
            if (store != null && Marshal.IsComObject(store)) Marshal.ReleaseComObject(store);
        }
    }
}
'@

Add-Type -TypeDefinition $source
[IdiosShortcutIdentity]::SetAppId([System.IO.Path]::GetFullPath($ShortcutPath), $AppID)

$registration = 'HKCU:\Software\Classes\AppUserModelId\' + $AppID
New-Item -Path $registration -Force | Out-Null
New-ItemProperty -Path $registration -Name 'DisplayName' -Value $DisplayName -PropertyType String -Force | Out-Null
if ($IconPath -and (Test-Path -LiteralPath $IconPath -PathType Leaf)) {
    $iconUri = ([System.Uri]([System.IO.Path]::GetFullPath($IconPath))).AbsoluteUri
    New-ItemProperty -Path $registration -Name 'IconUri' -Value $iconUri -PropertyType String -Force | Out-Null
}
Write-Output "Registered Windows toast identity $AppID."
