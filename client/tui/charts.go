// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2025-2026, ChaosAttractor <root@lostattractor.net>

package tui

import (
	"fmt"
	"math"
	"strings"
)

// brailleBit maps (subX in 0..1, subY in 0..3) to Unicode Braille pattern bits.
// Bit numbering:
//
//	(0,0)=0x01  (1,0)=0x08
//	(0,1)=0x02  (1,1)=0x10
//	(0,2)=0x04  (1,2)=0x20
//	(0,3)=0x40  (1,3)=0x80
var brailleBit = [4][2]rune{
	{0x01, 0x08},
	{0x02, 0x10},
	{0x04, 0x20},
	{0x40, 0x80},
}

// renderBrailleChart draws a high-resolution dual-series Unicode Braille chart
// inside (x, y, w, h). The top row displays the title and live/peak legend;
// the remaining rows draw a 2x4 sub-cell Braille plot with Y-axis labels.
func renderBrailleChart(
	s *Screen, x, y, w, h int,
	title string,
	seriesA, seriesB []float64,
	labelA, labelB string,
	styleA, styleB Style,
	fmtVal func(float64) string,
) {
	if w < 24 || h < 3 {
		return
	}

	var maxVal, curA, curB, peakA, peakB float64
	for _, v := range seriesA {
		if v > peakA {
			peakA = v
		}
	}
	if len(seriesA) > 0 {
		curA = seriesA[len(seriesA)-1]
	}
	for _, v := range seriesB {
		if v > peakB {
			peakB = v
		}
	}
	if len(seriesB) > 0 {
		curB = seriesB[len(seriesB)-1]
	}
	maxVal = max(peakA, peakB)
	if maxVal <= 0 {
		maxVal = 1
	}

	// Header row: title + legend
	cx := x
	cx += s.PutTruncated(cx, y, min(w, 34), "── "+title+" ", DefaultStyle().WithFG(ColorHiCyan).WithBold())
	if labelA != "" && cx+10 < x+w {
		seg := fmt.Sprintf("● %s %s (pk %s) ", labelA, fmtVal(curA), fmtVal(peakA))
		cx += s.PutTruncated(cx, y, x+w-cx, seg, styleA.WithBold())
	}
	if labelB != "" && cx+10 < x+w {
		seg := fmt.Sprintf("● %s %s (pk %s)", labelB, fmtVal(curB), fmtVal(peakB))
		s.PutTruncated(cx, y, x+w-cx, seg, styleB.WithBold())
	}

	plotY := y + 1
	plotH := h - 1
	if plotH < 2 {
		return
	}

	axisW := 9 // e.g. "12.4MB/s│"
	if w < 44 {
		axisW = 7
	}
	plotX := x + axisW
	plotW := w - axisW
	if plotW < 6 {
		return
	}

	axisStyle := DefaultStyle().WithFG(ColorGray)
	for row := range plotH {
		var tick string
		switch {
		case row == 0:
			tick = fmtVal(maxVal)
		case row == plotH-1:
			tick = "0"
		case plotH >= 4 && row == plotH/2:
			tick = fmtVal(maxVal / 2)
		}
		if tick != "" {
			s.PutRight(x, plotY+row, axisW-1, tick, axisStyle)
		}
		s.SetCell(plotX-1, plotY+row, '│', axisStyle)
	}

	subW := plotW * 2
	subH := plotH * 4
	dotsA := make([]rune, plotW*plotH)
	dotsB := make([]rune, plotW*plotH)

	sample := func(vals []float64, col int) float64 {
		if len(vals) == 0 {
			return 0
		}
		if len(vals) == 1 {
			return vals[0]
		}
		// Right-align recent samples when fewer than subW; resample when more.
		if len(vals) <= subW {
			offset := subW - len(vals)
			if col < offset {
				return 0
			}
			return vals[col-offset]
		}
		start := (col * len(vals)) / subW
		end := ((col + 1) * len(vals)) / subW
		if end <= start {
			end = min(len(vals), start+1)
		}
		peak := 0.0
		for i := start; i < end; i++ {
			if vals[i] > peak {
				peak = vals[i]
			}
		}
		return peak
	}

	plotSeries := func(vals []float64, grid []rune, fill bool) {
		if len(vals) == 0 {
			return
		}
		prevRow := -1
		for sx := range subW {
			v := sample(vals, sx)
			if v <= 0 {
				prevRow = -1
				continue
			}
			ratio := min(1.0, v/maxVal)
			sy := subH - 1 - int(math.Round(ratio*float64(subH-1)))
			sy = min(max(sy, 0), subH-1)
			cxCell := sx / 2
			subX := sx % 2
			if fill {
				for yDot := sy; yDot < subH; yDot++ {
					cyCell := yDot / 4
					grid[cyCell*plotW+cxCell] |= brailleBit[yDot%4][subX]
				}
			} else {
				// Connect vertically to previous point for crisp line continuity.
				lo, hi := sy, sy
				if prevRow >= 0 {
					lo = min(prevRow, sy)
					hi = max(prevRow, sy)
				}
				for yDot := lo; yDot <= hi; yDot++ {
					cyCell := yDot / 4
					grid[cyCell*plotW+cxCell] |= brailleBit[yDot%4][subX]
				}
			}
			prevRow = sy
		}
	}

	plotSeries(seriesA, dotsA, true)
	plotSeries(seriesB, dotsB, false)

	for row := range plotH {
		for col := range plotW {
			idx := row*plotW + col
			aMask := dotsA[idx]
			bMask := dotsB[idx]
			switch {
			case aMask == 0 && bMask == 0:
				if row == plotH-1 {
					s.SetCell(plotX+col, plotY+row, '┈', DefaultStyle().WithFG(238))
				}
			case bMask != 0 && aMask == 0:
				s.SetCell(plotX+col, plotY+row, 0x2800|bMask, styleB)
			case aMask != 0 && bMask == 0:
				s.SetCell(plotX+col, plotY+row, 0x2800|aMask, styleA)
			default:
				// Blend both dot masks and emphasize series B when it sits on top.
				s.SetCell(plotX+col, plotY+row, 0x2800|aMask|bMask, styleB.WithBold())
			}
		}
	}
}

type barSegment struct {
	label string
	value uint64
	style Style
}

// renderStackedBar draws a labeled horizontal proportional bar with colored blocks.
func renderStackedBar(s *Screen, x, y, w int, title string, segments []barSegment) {
	if w < 24 {
		return
	}
	var total uint64
	for _, seg := range segments {
		total += seg.value
	}
	labelW := 13
	cx := x
	s.PutTruncated(cx, y, labelW, title, DefaultStyle().WithFG(ColorHiCyan).WithBold())
	cx += labelW

	barW := min(max(10, w/3), max(10, w-labelW-36))
	if cx+barW > x+w {
		barW = max(4, x+w-cx)
	}
	if total == 0 {
		s.PutString(cx, y, barW, strings.Repeat("░", barW), DefaultStyle().WithFG(ColorGray))
		cx += barW + 1
		if cx < x+w {
			s.PutTruncated(cx, y, x+w-cx, "no data", DefaultStyle().WithFG(ColorGray))
		}
		return
	}

	used := 0
	for i, seg := range segments {
		if seg.value == 0 || used >= barW {
			continue
		}
		cells := int(math.Round(float64(seg.value) / float64(total) * float64(barW)))
		if cells == 0 {
			cells = 1
		}
		if i == len(segments)-1 || used+cells > barW {
			cells = barW - used
		}
		if cells <= 0 {
			continue
		}
		s.PutString(cx+used, y, cells, strings.Repeat("█", cells), seg.style)
		used += cells
	}
	if used < barW {
		s.PutString(cx+used, y, barW-used, strings.Repeat("░", barW-used), DefaultStyle().WithFG(ColorGray))
	}

	cx += barW + 1
	for _, seg := range segments {
		if seg.value == 0 || cx+6 >= x+w {
			continue
		}
		pct := (float64(seg.value) * 100.0) / float64(total)
		txt := fmt.Sprintf("%s %.0f%% ", seg.label, pct)
		cx += s.PutTruncated(cx, y, x+w-cx, txt, seg.style)
	}
}

var miniBarRunes = []rune{' ', '▏', '▎', '▍', '▌', '▋', '▊', '▉', '█'}

// renderMiniBar formats a compact fractional horizontal fill bar of width cells.
func renderMiniBar(ratio float64, width int) string {
	if width <= 0 {
		return ""
	}
	ratio = min(max(ratio, 0), 1)
	eighths := int(math.Round(ratio * float64(width*8)))
	full := eighths / 8
	rem := eighths % 8
	var b strings.Builder
	for range min(full, width) {
		b.WriteRune('█')
	}
	if full < width {
		if rem > 0 {
			b.WriteRune(miniBarRunes[rem])
			full++
		}
		for range width - full {
			b.WriteRune(' ')
		}
	}
	return b.String()
}
