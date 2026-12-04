# Generate Zilan Android launcher icons: white background + dark mark.
# Mark geometry mirrors frontend/public/logo.svg (viewBox 160x160).
# NOTE: keep this file ASCII-only. Windows PowerShell 5 reads BOM-less files as ANSI,
#       and CJK comments can corrupt the following statements.
Add-Type -AssemblyName System.Drawing

$resRoot = "E:\Zilan\mobile\android\app\src\main\res"
$fgColor = [System.Drawing.Color]::FromArgb(255, 51, 51, 51)
$white = [System.Drawing.Color]::White
$transparent = [System.Drawing.Color]::Transparent

$density = [ordered]@{
    "mdpi"    = @{ legacy = 48;  fg = 108 }
    "hdpi"    = @{ legacy = 72;  fg = 162 }
    "xhdpi"   = @{ legacy = 96;  fg = 216 }
    "xxhdpi"  = @{ legacy = 144; fg = 324 }
    "xxxhdpi" = @{ legacy = 192; fg = 432 }
}

function Draw-Logo {
    param($g, $canvasSize, $logoRatio)
    $g.ResetTransform()
    $scale = ($canvasSize * $logoRatio) / 160.0
    $g.TranslateTransform($canvasSize / 2.0, $canvasSize / 2.0)
    $g.ScaleTransform($scale, $scale)
    $g.TranslateTransform(-85, -72)

    $brush = New-Object System.Drawing.SolidBrush($fgColor)
    $g.FillEllipse($brush, 51, 33, 26, 26)

    $pen = New-Object System.Drawing.Pen($fgColor, 14)
    $g.DrawBezier($pen, 22, 100, 48, 74, 76, 74, 100, 100)
    $g.DrawBezier($pen, 100, 100, 118, 118, 140, 118, 148, 102)
    # round caps / joint (Pen enum unavailable in PS5, simulate with circles)
    $g.FillEllipse($brush, 15, 93, 14, 14)
    $g.FillEllipse($brush, 141, 95, 14, 14)
    $g.FillEllipse($brush, 93, 93, 14, 14)

    $pen.Dispose()
    $brush.Dispose()
    $g.ResetTransform()
}

foreach ($k in $density.Keys) {
    $dir = Join-Path $resRoot "mipmap-$k"
    if (-not (Test-Path $dir)) { New-Item -ItemType Directory -Path $dir | Out-Null }
    $legacy = $density[$k].legacy
    $fgSize = $density[$k].fg

    # 1) legacy square icon: white background + dark mark
    $bmp = New-Object System.Drawing.Bitmap($legacy, $legacy)
    $g = [System.Drawing.Graphics]::FromImage($bmp)
    try { $g.SmoothingMode = 4 } catch {}
    $g.Clear($white)
    Draw-Logo $g $legacy 0.70
    $g.Dispose()
    $bmp.Save((Join-Path $dir "ic_launcher.png"))
    $bmp.Dispose()

    # 2) round icon: white circle + dark mark
    $bmpR = New-Object System.Drawing.Bitmap($legacy, $legacy)
    $gR = [System.Drawing.Graphics]::FromImage($bmpR)
    try { $gR.SmoothingMode = 4 } catch {}
    $gR.Clear($transparent)
    $wb = New-Object System.Drawing.SolidBrush($white)
    $gR.FillEllipse($wb, 0, 0, $legacy - 1, $legacy - 1)
    $wb.Dispose()
    Draw-Logo $gR $legacy 0.62
    $gR.Dispose()
    $bmpR.Save((Join-Path $dir "ic_launcher_round.png"))
    $bmpR.Dispose()

    # 3) adaptive foreground: transparent + centered mark (bg color comes from ic_launcher_background)
    $bmpF = New-Object System.Drawing.Bitmap($fgSize, $fgSize)
    $gF = [System.Drawing.Graphics]::FromImage($bmpF)
    try { $gF.SmoothingMode = 4 } catch {}
    $gF.Clear($transparent)
    Draw-Logo $gF $fgSize 0.58
    $gF.Dispose()
    $bmpF.Save((Join-Path $dir "ic_launcher_foreground.png"))
    $bmpF.Dispose()

    Write-Output "generated mipmap-$k (legacy=$legacy fg=$fgSize)"
}
Write-Output "done"
