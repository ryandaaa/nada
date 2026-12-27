package app

import (
	"strconv"
)

func quality(codec string, kbps, hz int) [3]string {
	return [3]string{codec, strconv.Itoa(kbps) + " kbps", strconv.FormatFloat(float64(hz)/1000, 'f', -1, 64) + " kHz"}
}
