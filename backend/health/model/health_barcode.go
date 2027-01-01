package model

import (
	"image"
	"math"
	"slices"
	"strings"
)

// EAN-8, EAN-13 and UPC-A share the same four alternating run widths per digit.
// Require matching decoded lines and a valid check digit before suggesting a product.
var MealWidths = []string{"3211", "2221", "2122", "1411", "1132", "1231", "1114", "1312", "1213", "3112"}

var MealParity = []string{"LLLLLL", "LLGLGG", "LLGGLG", "LLGGGL", "LGLLGG", "LGGLLG", "LGGGLL", "LGLGLG", "LGLGGL", "LGGLGL"}

func MealCode(runs []int, n int) string {
	if len(runs) != 11+8*n {
		return ""
	}
	digit := func(part []int, allowG bool) (byte, byte) {
		length := part[0] + part[1] + part[2] + part[3]
		widths := [4]byte{}
		for i, x := range part {
			w := int(math.Round(7 * float64(x) / float64(length)))
			if w < 1 || w > 4 {
				return 0, 0
			}
			widths[i] = byte('0' + w)
		}
		if d := slices.Index(MealWidths, string(widths[:])); d >= 0 {
			return '0' + byte(d), 'L'
		}
		if allowG {
			slices.Reverse(widths[:])
			if d := slices.Index(MealWidths, string(widths[:])); d >= 0 {
				return '0' + byte(d), 'G'
			}
		}
		return 0, 0
	}
	var code, parity strings.Builder
	for i := 0; i < n*2; i++ {
		start := 3 + 4*i
		if i >= n {
			start += 5
		}
		d, p := digit(runs[start:start+4], i < n && n == 6)
		if d == 0 {
			return ""
		}
		code.WriteByte(d)
		if i < n {
			parity.WriteByte(p)
		}
	}
	barcode := code.String()
	if n == 6 {
		lead := slices.Index(MealParity, parity.String())
		if lead < 0 {
			return ""
		}
		barcode = string(byte('0'+lead)) + barcode
	}
	sum, weight := 0, 1
	for i := len(barcode) - 1; i >= 0; i-- {
		sum += int(barcode[i]-'0') * weight
		weight = 4 - weight
	}
	if sum%10 != 0 {
		return ""
	}
	return barcode
}

func MealBarcode(img image.Image) string {
	b := img.Bounds()
	matches := map[string]int{}
	for _, vertical := range []bool{false, true} {
		w, h := b.Dx(), b.Dy()
		if vertical {
			w, h = h, w
		}
		if w < 80 {
			continue
		}
		for i := 1; i < 33; i++ {
			y := h * i / 33
			line := make([]int, w)
			lo, hi := 256, 0
			for x := range line {
				a, c := x, y
				if vertical {
					a, c = y, x
				}
				r, g, blue, _ := img.At(b.Min.X+a, b.Min.Y+c).RGBA()
				v := int((r*3 + g*6 + blue) / 2560)
				line[x] = v
				lo = min(lo, v)
				hi = max(hi, v)
			}
			if hi-lo < 50 {
				continue
			}
			runs := []int{0}
			for _, v := range line {
				black := v < (lo+hi)/2
				if black != (len(runs)%2 == 0) {
					runs = append(runs, 1)
				} else {
					runs[len(runs)-1]++
				}
			}
			one := ""
			for _, n := range []int{6, 4} {
				size := 11 + 8*n
				for j := 1; j+size <= len(runs); j += 2 {
					if runs[j-1] < 2*runs[j] || runs[j] > 2*runs[j+1] || runs[j+1] > 2*runs[j] {
						continue
					}
					candidate := runs[j : j+size]
					one = MealCode(candidate, n)
					if one == "" {
						slices.Reverse(candidate)
						one = MealCode(candidate, n)
						slices.Reverse(candidate)
					}
					if one != "" {
						break
					}
				}
				if one != "" {
					break
				}
			}
			if one != "" {
				matches[one]++
				if matches[one] >= 2 {
					return one
				}
			}
		}
	}
	return ""
}
