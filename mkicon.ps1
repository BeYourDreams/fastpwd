# 把图标源图变成 exe 图标：生成多尺寸 ICO，并用 UpdateResource 注入 exe。
# 用法：powershell -ExecutionPolicy Bypass -File mkicon.ps1   （在 go build 之后跑）
$ErrorActionPreference = "Stop"
$dir  = Split-Path -Parent $MyInvocation.MyCommand.Path
$exe  = Join-Path $dir "快速密码输入.exe"
$pngSrc = Join-Path $dir "ico.ico"
$webp = Join-Path $dir "icon.webp"
$png  = Join-Path $dir "_icon512.png"
$ico  = Join-Path $dir "app.ico"

# 1) 准备 512x512 PNG 源图
$src = $null
if (Test-Path $pngSrc) {
  # ico.ico 在本项目里是 PNG 源图（文件名沿用历史）
  $src = $pngSrc
} elseif (Test-Path $webp) {
  if (-not (Test-Path $png) -or (Get-Item $webp).LastWriteTime -gt (Get-Item $png).LastWriteTime) {
    $html = Join-Path $dir "_icon.html"
    Set-Content -Path $html -Value '<!doctype html><meta charset="utf-8"><style>html,body{margin:0;padding:0;background:transparent}img{width:512px;height:512px;object-fit:contain;display:block}</style><img src="icon.webp">' -Encoding Ascii
    $edge = @("C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe", "C:\Program Files\Microsoft\Edge\Application\msedge.exe") | Where-Object { Test-Path $_ } | Select-Object -First 1
    if (-not $edge) { throw "找不到 msedge.exe，无法解码 icon.webp" }
    $url = "file:///" + ($html -replace "\", "/")
    Start-Process -FilePath $edge -ArgumentList @("--headless=new","--no-sandbox","--disable-gpu","--hide-scrollbars","--force-device-scale-factor=1","--default-background-color=00000000","--window-size=512,512","--virtual-time-budget=2000","--user-data-dir=$dir\_edgeshot","--screenshot=$png",$url) -Wait
    Remove-Item $html -Force
    Start-Sleep -Milliseconds 300
  }
  $src = $png
} else {
  throw "找不到图标源文件（ico.ico / icon.webp）"
}
if (-not (Test-Path $src)) { throw "图标源图不存在: $src" }

# 2) PNG -> ICO（按 alpha 裁边后居中缩放；<=48 用 32bpp DIB，256 用 PNG）
Add-Type -AssemblyName System.Drawing
Add-Type -ReferencedAssemblies System.Drawing @"
using System;
using System.Collections.Generic;
using System.Drawing;
using System.Drawing.Imaging;
using System.IO;
using System.Runtime.InteropServices;

public static class Ic {
  static Rectangle Bounds(Bitmap b) {
    var full = new Rectangle(0, 0, b.Width, b.Height);
    var d = b.LockBits(full, ImageLockMode.ReadOnly, PixelFormat.Format32bppArgb);
    int[] px = new int[d.Stride * b.Height / 4];
    Marshal.Copy(d.Scan0, px, 0, px.Length);
    b.UnlockBits(d);
    int x0 = b.Width, y0 = b.Height, x1 = -1, y1 = -1;
    for (int y = 0; y < b.Height; y++)
      for (int x = 0; x < b.Width; x++)
        if ((px[y * d.Stride / 4 + x] & unchecked((int)0xFF000000)) != 0) {
          if (x < x0) x0 = x; if (x > x1) x1 = x; if (y < y0) y0 = y; if (y > y1) y1 = y;
        }
    if (x1 < 0) return full;
    return new Rectangle(x0, y0, x1 - x0 + 1, y1 - y0 + 1);
  }

  static Bitmap Scale(Bitmap src, Rectangle cut, int size) {
    var bmp = new Bitmap(size, size, PixelFormat.Format32bppArgb);
    using (var g = Graphics.FromImage(bmp)) {
      g.InterpolationMode = System.Drawing.Drawing2D.InterpolationMode.HighQualityBicubic;
      g.PixelOffsetMode = System.Drawing.Drawing2D.PixelOffsetMode.HighQuality;
      g.SmoothingMode = System.Drawing.Drawing2D.SmoothingMode.AntiAlias;
      g.CompositingMode = System.Drawing.Drawing2D.CompositingMode.SourceOver;
      float k = (float)Math.Floor(size * 0.96 / Math.Max(cut.Width, cut.Height) * 1000) / 1000;
      int w = Math.Max(1, (int)(cut.Width * k)), h = Math.Max(1, (int)(cut.Height * k));
      g.DrawImage(src, new Rectangle((size - w) / 2, (size - h) / 2, w, h), cut, GraphicsUnit.Pixel);
    }
    return bmp;
  }

  static byte[] Dib(Bitmap b) {
    var r = new Rectangle(0, 0, b.Width, b.Height);
    var d = b.LockBits(r, ImageLockMode.ReadOnly, PixelFormat.Format32bppArgb);
    byte[] px = new byte[d.Stride * b.Height];
    Marshal.Copy(d.Scan0, px, 0, px.Length);
    b.UnlockBits(d);
    var ms = new MemoryStream();
    var w = new BinaryWriter(ms);
    w.Write(40); w.Write(b.Width); w.Write(b.Height * 2); w.Write((short)1); w.Write((short)32);
    w.Write(0); w.Write(px.Length); w.Write(0); w.Write(0); w.Write(0); w.Write(0);
    for (int y = b.Height - 1; y >= 0; y--) w.Write(px, y * d.Stride, b.Width * 4);
    int maskRow = ((b.Width + 31) / 32) * 4;
    for (int y = 0; y < b.Height; y++) w.Write(new byte[maskRow]);
    return ms.ToArray();
  }

  static byte[] Png(Bitmap b) {
    var ms = new MemoryStream();
    b.Save(ms, ImageFormat.Png);
    return ms.ToArray();
  }

  public static byte[] Build(string pngPath, int[] sizes) {
    using (var src = new Bitmap(pngPath)) {
      var cut = Bounds(src);
      var imgs = new List<byte[]>();
      var es = new List<IconDirEntry>();
      int off = 6 + 16 * sizes.Length;
      foreach (int s in sizes) {
        using (var bmp = Scale(src, cut, s)) {
          byte[] data = s > 128 ? Png(bmp) : Dib(bmp);
          imgs.Add(data);
          es.Add(new IconDirEntry { w = (byte)(s >= 256 ? 0 : s), h = (byte)(s >= 256 ? 0 : s), c = 0, r = 0, p = 1, bpp = 32, size = (uint)data.Length, ofs = (uint)off });
          off += data.Length;
        }
      }
      var ms = new MemoryStream();
      var bw = new BinaryWriter(ms);
      bw.Write((short)0); bw.Write((short)1); bw.Write((short)sizes.Length);
      foreach (var e in es) { bw.Write(e.w); bw.Write(e.h); bw.Write(e.c); bw.Write(e.r); bw.Write(e.p); bw.Write(e.bpp); bw.Write(e.size); bw.Write(e.ofs); }
      foreach (var d in imgs) bw.Write(d);
      return ms.ToArray();
    }
  }

  [StructLayout(LayoutKind.Sequential)] public struct IconDirEntry { public byte w, h, c, r; public ushort p, bpp; public uint size, ofs; }

  [DllImport("kernel32.dll", SetLastError = true, CharSet = CharSet.Unicode)]
  static extern IntPtr BeginUpdateResource(string path, bool deleteExisting);
  [DllImport("kernel32.dll", SetLastError = true)]
  static extern bool UpdateResource(IntPtr h, IntPtr type, IntPtr name, ushort lang, byte[] data, int size);
  [DllImport("kernel32.dll", SetLastError = true)]
  static extern bool EndUpdateResource(IntPtr h, bool discard);

  public static bool Inject(string exePath, byte[] ico) {
    var br = new BinaryReader(new MemoryStream(ico));
    br.BaseStream.Position = 2;
    short count = br.ReadInt16();
    br.BaseStream.Position = 6;
    var entries = new List<IconDirEntry>();
    for (int i = 0; i < count; i++) {
      var e = new IconDirEntry();
      e.w = br.ReadByte(); e.h = br.ReadByte(); e.c = br.ReadByte(); e.r = br.ReadByte();
      e.p = br.ReadUInt16(); e.bpp = br.ReadUInt16(); e.size = br.ReadUInt32(); e.ofs = br.ReadUInt32();
      entries.Add(e);
    }
    // RT_GROUP_ICON uses GRPICONDIRENTRY (id ushort) instead of ICO offset (uint).
    var grp = new MemoryStream(); var gw = new BinaryWriter(grp);
    gw.Write((short)0); gw.Write((short)1); gw.Write((short)count);
    for (int i = 0; i < count; i++) {
      var e = entries[i];
      gw.Write(e.w); gw.Write(e.h); gw.Write(e.c); gw.Write(e.r); gw.Write(e.p); gw.Write(e.bpp); gw.Write(e.size); gw.Write((ushort)(i + 1));
    }

    IntPtr h = BeginUpdateResource(exePath, false);
    if (h == IntPtr.Zero) { Console.WriteLine("BeginUpdateResource 失败 " + Marshal.GetLastWin32Error()); return false; }

    for (int i = 0; i < count; i++) {
      byte[] data = new byte[entries[i].size];
      Array.Copy(ico, (int)entries[i].ofs, data, 0, data.Length);
      if (!UpdateResource(h, (IntPtr)3, (IntPtr)(i + 1), 0, data, data.Length)) {
        Console.WriteLine("UpdateResource RT_ICON 失败 " + Marshal.GetLastWin32Error()); return false;
      }
    }
    byte[] g = grp.ToArray();
    if (!UpdateResource(h, (IntPtr)14, (IntPtr)1, 0, g, g.Length)) {
      Console.WriteLine("UpdateResource RT_GROUP_ICON 失败 " + Marshal.GetLastWin32Error()); return false;
    }
    if (!EndUpdateResource(h, false)) { Console.WriteLine("EndUpdateResource 失败 " + Marshal.GetLastWin32Error()); return false; }
    return true;
  }
}
"@
$bytes = [Ic]::Build($src, @(16, 32, 48, 256))
[IO.File]::WriteAllBytes($ico, $bytes)
"ico=$($ico) bytes=$($bytes.Length) src=$src"
if ([Ic]::Inject($exe, $bytes)) { "injected -> $exe" } else { throw "注入失败" }
$probe = [System.Drawing.Icon]::ExtractAssociatedIcon($exe)
"extracted=$($probe.Width)x$($probe.Height)"
