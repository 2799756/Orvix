# WinRT runs locally. The caller provides a PDF on stdin, never PowerShell source.
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
Add-Type -AssemblyName System.Runtime.WindowsRuntime
$null = [Windows.Data.Pdf.PdfDocument,Windows.Data.Pdf,ContentType=WindowsRuntime]
$null = [Windows.Storage.Streams.InMemoryRandomAccessStream,Windows.Storage.Streams,ContentType=WindowsRuntime]
$null = [Windows.Graphics.Imaging.BitmapDecoder,Windows.Graphics.Imaging,ContentType=WindowsRuntime]
$null = [Windows.Media.Ocr.OcrEngine,Windows.Foundation,ContentType=WindowsRuntime]
$null = [Windows.Globalization.Language,Windows.Globalization,ContentType=WindowsRuntime]
$methods = [System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object { $_.Name -eq 'AsTask' -and $_.GetParameters().Length -eq 1 }
$asyncResult = $methods | Where-Object { $_.IsGenericMethod -and $_.GetGenericArguments().Length -eq 1 } | Select-Object -First 1
$asyncAction = $methods | Where-Object { !$_.IsGenericMethod } | Select-Object -First 1
function Wait-WinRTResult($operation,[type]$type) {
    $asyncResult.MakeGenericMethod($type).Invoke($null,@($operation)).GetAwaiter().GetResult()
}
function Read-PageText($page) {
    $output = [Windows.Storage.Streams.InMemoryRandomAccessStream]::new()
    $bitmap = $null
    try {
        $opts = [Windows.Data.Pdf.PdfPageRenderOptions]::new()
        $scale = [Math]::Min(2.0, $limit / [Math]::Max($page.Size.Width,$page.Size.Height))
        $opts.DestinationWidth = [uint32][Math]::Max(1.0,$page.Size.Width * $scale)
        $opts.DestinationHeight = [uint32][Math]::Max(1.0,$page.Size.Height * $scale)
        $asyncAction.Invoke($null,@($page.RenderToStreamAsync($output,$opts))).Wait()
        $output.Seek(0)
        $decoder = Wait-WinRTResult ([Windows.Graphics.Imaging.BitmapDecoder]::CreateAsync($output)) ([Windows.Graphics.Imaging.BitmapDecoder])
        $bitmap = Wait-WinRTResult ($decoder.GetSoftwareBitmapAsync()) ([Windows.Graphics.Imaging.SoftwareBitmap])
        $text = ''
        foreach ($engine in $engines) {
            $result = Wait-WinRTResult ($engine.RecognizeAsync($bitmap)) ([Windows.Media.Ocr.OcrResult])
            $candidate = ($result.Lines | ForEach-Object { $_.Text }) -join [char]10
            if ($candidate) { $text = $candidate }
            if ($text -match '[\u3400-\u9fff]') { break }
        }
        return ($text -replace '(?<=[\u3400-\u9fff]) +(?=[\u3400-\u9fff])','')
    } finally {
        if ($bitmap) { $bitmap.Dispose() }
        $output.Dispose()
        $page.Dispose()
    }
}
$engines = @(foreach ($language in 'zh-Hans','en-US') {
    $engine = [Windows.Media.Ocr.OcrEngine]::TryCreateFromLanguage([Windows.Globalization.Language]::new($language))
    if ($engine) { $engine }
})
$limit = [Math]::Min(3000,[int][Windows.Media.Ocr.OcrEngine]::MaxImageDimension)
$path = [IO.Path]::Combine([IO.Path]::GetTempPath(),[IO.Path]::GetRandomFileName())
$source = [IO.FileStream]::new($path,'CreateNew','ReadWrite','None',65536,'DeleteOnClose')
try {
    [Console]::OpenStandardInput().CopyTo($source)
    $source.Position = 0
    $stream = [IO.WindowsRuntimeStreamExtensions]::AsRandomAccessStream($source)
    # The inbox PDF text filter keeps font mappings and exact digits. Use the
    # same private stream for rendering when a page has no usable text.
    $pages = @()
    try {
        Add-Type -TypeDefinition @"
using System;
using System.Text;
using System.Collections.Generic;
using System.Runtime.InteropServices;
using System.Runtime.InteropServices.ComTypes;

[ComImport, Guid("89BCB740-6119-101A-BCB7-00DD010655AF"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
interface IFilter {
    [PreserveSig] int Init(uint flags, uint count, IntPtr attributes, out uint result);
    [PreserveSig] int GetChunk(IntPtr chunk);
    [PreserveSig] int GetText(ref uint length, [Out, MarshalAs(UnmanagedType.LPWStr)] StringBuilder text);
}
[ComImport, Guid("B824B49D-22AC-4161-AC8A-9916E8FA3F7F"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
interface IInitializeWithStream { void Initialize(IStream stream, uint mode); }

public static class PdfText {
    [DllImport("shcore.dll", PreserveSig=false)]
    static extern void CreateStreamOverRandomAccessStream([MarshalAs(UnmanagedType.IUnknown)] object stream, ref Guid id, out IStream value);

    public static string[] Pages(object source) {
        var filter = (IFilter)Activator.CreateInstance(Type.GetTypeFromCLSID(new Guid("6C337B26-3E38-4F98-813B-FBA18BAB64F5")));
        var chunk = Marshal.AllocHGlobal(128);
        IStream input = null;
        try {
            var id = typeof(IStream).GUID;
            CreateStreamOverRandomAccessStream(source, ref id, out input);
            ((IInitializeWithStream)filter).Initialize(input, 0);
            uint status;
            Marshal.ThrowExceptionForHR(filter.Init(0, 0, IntPtr.Zero, out status));
            var pages = new List<string>();
            int total = 0;
            for (int i = 0; i < 10000 && filter.GetChunk(chunk) == 0; i++) {
                // STAT_CHUNK.flags at byte 8, CHUNK_TEXT = 1.
                if ((Marshal.ReadInt32(chunk, 8) & 1) == 0) continue;
                var text = new StringBuilder();
                for (;;) {
                    uint length = 8192;
                    var buf = new StringBuilder(8192);
                    int hr = filter.GetText(ref length, buf);
                    if (hr < 0 || length == 0) break;
                    total += (int)length;
                    if (total > 8388608) throw new InvalidOperationException();
                    text.Append(buf);
                    if (hr != 0) break;
                }
                pages.Add(text.ToString());
            }
            return pages.ToArray();
        } finally {
            Marshal.FreeHGlobal(chunk);
            Marshal.FinalReleaseComObject(filter);
            if (input != null) Marshal.ReleaseComObject(input);
        }
    }
}
"@
        $pages = [PdfText]::Pages($stream)
    } catch { $pages = @() }
    $stream.Seek(0)
    $pdf = Wait-WinRTResult ([Windows.Data.Pdf.PdfDocument]::LoadFromStreamAsync($stream)) ([Windows.Data.Pdf.PdfDocument])
    for ($i=0; $i -lt $pdf.PageCount; $i++) {
        if ($i -gt 0) { [Console]::Write([char]12) }
        $text = ''
        if ($pages.Count -eq $pdf.PageCount) { $text = $pages[$i] }
        if ([string]::IsNullOrWhiteSpace($text) -or $text -match '[\uFFFD\x00]') {
            if (!$engines.Count) { exit 11 }
            $text = Read-PageText ($pdf.GetPage($i))
        }
        [Console]::Write($text)
    }
} finally {
    $source.Dispose()
}
