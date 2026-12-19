// frame 模块的缩略图拼板：把一组帧按行列拼成一张图，每格左下角标出时刻。
// 一张图看完一段区间，比逐张读图省得多；找到目标后再按时刻取单帧。文字用内置点阵字体绘制，不依赖 ffmpeg 的 drawtext。
package frame

import (
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
)

// CellGap 是格子之间的间隔像素。
const CellGap = 4

// Grid 把 shots 按 cols 列拼成一张 JPEG 写到 path，返回成品宽高。
func Grid(shots []Shot, cols int, path string) (int, int, error) {
	imgs := make([]image.Image, len(shots))
	cw, ch := 0, 0
	for i, s := range shots {
		f, err := os.Open(s.Path)
		if err != nil {
			return 0, 0, err
		}
		img, err := jpeg.Decode(f)
		f.Close()
		if err != nil {
			return 0, 0, err
		}
		imgs[i] = img
		cw, ch = max(cw, img.Bounds().Dx()), max(ch, img.Bounds().Dy())
	}
	rows := (len(shots) + cols - 1) / cols
	board := image.NewRGBA(image.Rect(0, 0, cols*cw+(cols-1)*CellGap, rows*ch+(rows-1)*CellGap))
	draw.Draw(board, board.Bounds(), image.NewUniform(color.Black), image.Point{}, draw.Src)
	for i, img := range imgs {
		x, y := i%cols*(cw+CellGap), i/cols*(ch+CellGap)
		cell := image.Rect(x, y, x+cw, y+ch)
		b := img.Bounds()
		at := image.Pt(x+(cw-b.Dx())/2, y+(ch-b.Dy())/2)
		draw.Draw(board, image.Rectangle{Min: at, Max: at.Add(b.Size())}, img, b.Min, draw.Src)
		label(board, cell, Stamp(shots[i].At))
	}
	out, err := os.Create(path + ".part")
	if err != nil {
		return 0, 0, err
	}
	err = jpeg.Encode(out, board, &jpeg.Options{Quality: 85})
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(path + ".part")
		return 0, 0, err
	}
	return board.Bounds().Dx(), board.Bounds().Dy(), os.Rename(path+".part", path)
}

// label 在格子左下角画半透明底与白字。字号随格宽缩放，保证缩略后仍可读。
func label(dst *image.RGBA, cell image.Rectangle, text string) {
	scale := max(2, cell.Dx()/160)
	pad := scale * 2
	w := len(text)*(glyphW+1)*scale - scale + 2*pad
	h := glyphH*scale + 2*pad
	box := image.Rect(cell.Min.X, cell.Max.Y-h, cell.Min.X+w, cell.Max.Y)
	draw.Draw(dst, box, image.NewUniform(color.RGBA{0, 0, 0, 170}), image.Point{}, draw.Over)
	x := box.Min.X + pad
	for _, r := range text {
		rows, ok := glyphs[r]
		if !ok {
			x += (glyphW + 1) * scale
			continue
		}
		for gy, row := range rows {
			for gx := range glyphW {
				if row[gx] != '#' {
					continue
				}
				px := image.Rect(x+gx*scale, box.Min.Y+pad+gy*scale, x+(gx+1)*scale, box.Min.Y+pad+(gy+1)*scale)
				draw.Draw(dst, px, image.NewUniform(color.White), image.Point{}, draw.Src)
			}
		}
		x += (glyphW + 1) * scale
	}
}

// 5×7 点阵，只含时刻用到的字符。
const glyphW, glyphH = 5, 7

var glyphs = map[rune][glyphH]string{
	'0': {" ### ", "#   #", "#  ##", "# # #", "##  #", "#   #", " ### "},
	'1': {"  #  ", " ##  ", "  #  ", "  #  ", "  #  ", "  #  ", " ### "},
	'2': {" ### ", "#   #", "    #", "   # ", "  #  ", " #   ", "#####"},
	'3': {"#####", "   # ", "  #  ", "   # ", "    #", "#   #", " ### "},
	'4': {"   # ", "  ## ", " # # ", "#  # ", "#####", "   # ", "   # "},
	'5': {"#####", "#    ", "#### ", "    #", "    #", "#   #", " ### "},
	'6': {"  ## ", " #   ", "#    ", "#### ", "#   #", "#   #", " ### "},
	'7': {"#####", "    #", "   # ", "  #  ", " #   ", " #   ", " #   "},
	'8': {" ### ", "#   #", "#   #", " ### ", "#   #", "#   #", " ### "},
	'9': {" ### ", "#   #", "#   #", " ####", "    #", "   # ", " ##  "},
	':': {"     ", "  #  ", "  #  ", "     ", "  #  ", "  #  ", "     "},
	'.': {"     ", "     ", "     ", "     ", "     ", " ##  ", " ##  "},
}
