# Generates the AIteamwork app icon assets from code (no external tools, no binary deps).
#
#   powershell -NoProfile -ExecutionPolicy Bypass -File tools\make_icon.ps1
#
# Outputs (committed to the repo):
#   assets\icon-1024.png   master artwork (docs / store listings)
#   assets\icon-256.png    preview
#   assets\app.ico         multi-size icon (16/24/32/48/64/128/256) embedded into the exe
#
# Design "EA2": light (near-white) rounded plate + aurora gradient ring + three dots;
# the dots sit exactly on the ring midline at -90 (top), 150 (lower-left), 30 (lower-right).
# Every constant below is mirrored by the inline SVG in ui/index.html.
$ErrorActionPreference = "Stop"
Add-Type -AssemblyName System.Drawing

$repoRoot = Split-Path -Parent $PSScriptRoot
$assetDir = Join-Path $repoRoot "assets"
if (-not (Test-Path $assetDir)) { New-Item -ItemType Directory -Path $assetDir | Out-Null }

$STROKE_PCT   = 0.082   # ring thickness, fraction of the canvas
$DOT_PCT      = 0.200   # dot diameter, fraction of the canvas
$OUTER_PAD_PCT = 0.110  # gap between ring midline and canvas edge
$PLATE_PAD_PCT = 0.035  # gap between plate and canvas edge
$PLATE_RAD_PCT = 0.225  # plate corner radius
$PLATE_ANGLE  = 60.0
$RING_ANGLE   = 55.0
$DOT_ANGLE    = 70.0
$DOT_DARK     = 0.72    # dots get a two-stop gradient to this darker factor
$ANGLES       = @(-90.0, 150.0, 30.0)
$PLATE_FROM   = @(245, 243, 255)  # #F5F3FF light violet
$PLATE_TO     = @(236, 254, 255)  # #ECFEFF light cyan
$RING_STOPS   = @(@(8, 145, 178), @(79, 70, 229), @(192, 38, 211))  # #0891B2 #4F46E5 #C026D3
$DOT_COLORS   = @(@(8, 145, 178), @(79, 70, 229), @(192, 38, 211))
$ICO_SIZES    = @(16, 24, 32, 48, 64, 128, 256)

function C($rgb) { [System.Drawing.Color]::FromArgb(255, $rgb[0], $rgb[1], $rgb[2]) }

function New-LinBrush($rect, $colors, $positions, [double]$angle) {
  $br = New-Object System.Drawing.Drawing2D.LinearGradientBrush($rect, $colors[0], $colors[$colors.Count - 1], [single]$angle)
  if ($colors.Count -gt 2) {
    $cb = New-Object System.Drawing.Drawing2D.ColorBlend($colors.Count)
    $cb.Colors = [System.Drawing.Color[]]$colors
    $cb.Positions = [single[]]$positions
    $br.InterpolationColors = $cb
  }
  return $br
}

function RoundedPath([single]$x, [single]$y, [single]$w, [single]$h, [single]$rad) {
  $p = New-Object System.Drawing.Drawing2D.GraphicsPath
  $d = $rad * 2
  $p.AddArc($x, $y, $d, $d, 180, 90)
  $p.AddArc($x + $w - $d, $y, $d, $d, 270, 90)
  $p.AddArc($x + $w - $d, $y + $h - $d, $d, $d, 0, 90)
  $p.AddArc($x, $y + $h - $d, $d, $d, 90, 90)
  $p.CloseFigure()
  return $p
}

function Draw-Icon([int]$size) {
  $bmp = New-Object System.Drawing.Bitmap($size, $size, [System.Drawing.Imaging.PixelFormat]::Format32bppArgb)
  $g = [System.Drawing.Graphics]::FromImage($bmp)
  $g.SmoothingMode = [System.Drawing.Drawing2D.SmoothingMode]::AntiAlias
  $g.InterpolationMode = [System.Drawing.Drawing2D.InterpolationMode]::HighQualityBicubic
  $g.PixelOffsetMode = [System.Drawing.Drawing2D.PixelOffsetMode]::HighQuality
  $g.CompositingQuality = [System.Drawing.Drawing2D.CompositingQuality]::HighQuality
  $g.Clear([System.Drawing.Color]::Transparent)

  $S = [single]$size
  $cx = $S / 2.0
  $cy = $S / 2.0

  # ---- rounded plate ----
  $pad = [single]($S * $PLATE_PAD_PCT)
  $plateRect = New-Object System.Drawing.RectangleF($pad, $pad, ($S - 2 * $pad), ($S - 2 * $pad))
  $bgBrush = New-LinBrush $plateRect @((C $PLATE_FROM), (C $PLATE_TO)) @(0.0, 1.0) $PLATE_ANGLE
  $plate = RoundedPath $pad $pad ($S - 2 * $pad) ($S - 2 * $pad) ([single]($S * $PLATE_RAD_PCT))
  $g.FillPath($bgBrush, $plate)
  $plate.Dispose(); $bgBrush.Dispose()

  # ---- aurora ring ----
  $stroke = [single]($S * $STROKE_PCT)
  $rMean = [single]($S / 2.0 - $S * $OUTER_PAD_PCT - $stroke / 2.0)
  # PenAlignment::Center inflates the path by stroke/2, so the path box uses rMean
  # (not rMean - stroke/2) and the ring midline lands on rMean.
  $ringRect = New-Object System.Drawing.RectangleF(($cx - $rMean), ($cy - $rMean), (2 * $rMean), (2 * $rMean))
  $ringBrush = New-LinBrush $ringRect @((C $RING_STOPS[0]), (C $RING_STOPS[1]), (C $RING_STOPS[2])) @(0.0, 0.5, 1.0) $RING_ANGLE
  $pen = New-Object System.Drawing.Pen($ringBrush, $stroke)
  $pen.Alignment = [System.Drawing.Drawing2D.PenAlignment]::Center
  $g.DrawEllipse($pen, $ringRect)
  $pen.Dispose(); $ringBrush.Dispose()

  # ---- three dots on the ring midline ----
  $dotR = [single]($S * $DOT_PCT / 2.0)
  for ($i = 0; $i -lt 3; $i++) {
    $a = $ANGLES[$i] * [Math]::PI / 180.0
    $dx = [single]($cx + $rMean * [Math]::Cos($a))
    $dy = [single]($cy + $rMean * [Math]::Sin($a))
    $dRect = New-Object System.Drawing.RectangleF(($dx - $dotR), ($dy - $dotR), (2 * $dotR), (2 * $dotR))
    $base = C $DOT_COLORS[$i]
    $dark = [System.Drawing.Color]::FromArgb(255, [int]($DOT_COLORS[$i][0] * $DOT_DARK), [int]($DOT_COLORS[$i][1] * $DOT_DARK), [int]($DOT_COLORS[$i][2] * $DOT_DARK))
    $dBrush = New-LinBrush $dRect @($base, $dark) @(0.0, 1.0) $DOT_ANGLE
    $g.FillEllipse($dBrush, $dRect)
    $dBrush.Dispose()
  }

  $g.Dispose()
  return $bmp
}

# Classic BMP/DIB ICO (32bpp BGRA, bottom-up rows, 1bpp AND mask) - understood by
# the Windows shell, rsrc and every other resource compiler.
function Write-Ico([string]$path, $bitmaps) {
  $blobs = @()
  foreach ($bmp in $bitmaps) {
    $w = $bmp.Width
    $h = $bmp.Height
    $ms = New-Object System.IO.MemoryStream
    $bw = New-Object System.IO.BinaryWriter($ms)
    $bw.Write([uint32]40)               # biSize
    $bw.Write([int32]$w)
    $bw.Write([int32]($h * 2))          # biHeight = XOR + AND mask
    $bw.Write([uint16]1)                # biPlanes
    $bw.Write([uint16]32)               # biBitCount
    $bw.Write([uint32]0)                # BI_RGB
    $bw.Write([uint32]($w * $h * 4))    # biSizeImage
    $bw.Write([int32]0); $bw.Write([int32]0)
    $bw.Write([uint32]0); $bw.Write([uint32]0)
    for ($y = $h - 1; $y -ge 0; $y--) {
      for ($x = 0; $x -lt $w; $x++) {
        $c = $bmp.GetPixel($x, $y)
        $bw.Write([byte]$c.B); $bw.Write([byte]$c.G); $bw.Write([byte]$c.R); $bw.Write([byte]$c.A)
      }
    }
    $maskRow = [int]([Math]::Ceiling($w / 32.0) * 4)
    $zeros = New-Object 'byte[]' ($maskRow * $h)
    $bw.Write($zeros)
    $bw.Flush()
    $blobs += , $ms.ToArray()
    $bw.Dispose()
  }

  $n = $bitmaps.Count
  $offset = 6 + 16 * $n
  $out = New-Object System.IO.MemoryStream
  $ow = New-Object System.IO.BinaryWriter($out)
  $ow.Write([uint16]0); $ow.Write([uint16]1); $ow.Write([uint16]$n)
  for ($i = 0; $i -lt $n; $i++) {
    $dim = $bitmaps[$i].Width
    if ($dim -ge 256) { $dim = 0 }     # 0 means 256 in the ICO directory
    $ow.Write([byte]$dim); $ow.Write([byte]$dim)
    $ow.Write([byte]0); $ow.Write([byte]0)   # palette count, reserved
    $ow.Write([uint16]1); $ow.Write([uint16]32)
    $ow.Write([uint32]$blobs[$i].Length)
    $ow.Write([uint32]$offset)
    $offset += $blobs[$i].Length
  }
  foreach ($b in $blobs) { $ow.Write($b) }
  $ow.Flush()
  [System.IO.File]::WriteAllBytes($path, $out.ToArray())
  $ow.Dispose()
}

$master = Draw-Icon 1024
$master.Save((Join-Path $assetDir "icon-1024.png"), [System.Drawing.Imaging.ImageFormat]::Png)
$preview = Draw-Icon 256
$preview.Save((Join-Path $assetDir "icon-256.png"), [System.Drawing.Imaging.ImageFormat]::Png)
$preview.Dispose()
$master.Dispose()

$icoBitmaps = @()
foreach ($sz in $ICO_SIZES) { $icoBitmaps += , (Draw-Icon $sz) }
Write-Ico (Join-Path $assetDir "app.ico") $icoBitmaps
foreach ($b in $icoBitmaps) { $b.Dispose() }

"OK icon-1024.png icon-256.png app.ico"
Get-ChildItem $assetDir | ForEach-Object { "FILE {0} {1} bytes" -f $_.Name, $_.Length }
