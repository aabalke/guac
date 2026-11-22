package utils

import (
	"math"

	"golang.org/x/exp/constraints"
)

/* ToFloat32 converts any integer type into a float32.
*  The bitCnt specifies the number of bits the input has. e.g. a int32 would
*  have 32, a custom integer int10 would have 10.
*  The bitFractional is the number of bits which are fractional and under the
*  decimal place.
*  NOTE: All integers are treated as signed, even if the value has type unsigned
 */
func ToFloat32[T constraints.Integer](v T, bitCnt, bitFractional int) float32 {
	// always signed, even if uint is input
	shift := (64 - bitCnt)
	a := int64(uint64(v)<<shift) >> shift
	return float32(a) / float32(int(1)<<bitFractional)
}

func ConvertFromFloat(f float32, bitFractional uint8) uint32 {
	scaled := f * float32(uint64(1)<<bitFractional)
	val := int32(math.Round(float64(scaled)))
	return uint32(val)
}

func ConvertFromFloat4_0_12(f float32) uint16 {
	const (
		bitFractional = 12
		totalBits     = 16
		signBits      = 4
	)

	var (
		scaled = f * float32(1<<bitFractional)
		val    = int16(math.Round(float64(scaled)))

		maxAllowed = int16((1<<(signBits-1))-1) << bitFractional // 7 << 12
		minAllowed = -int16(1<<(signBits-1)) << bitFractional    // -8 << 12
	)

	if val > maxAllowed {
		val = maxAllowed
	} else if val < minAllowed {
		val = minAllowed
	}

	return uint16(val)
}

func FloatRound(v, step float32) float32 {
	return float32(math.Round(float64(v/step))) * step
}

func FloatFloor(v, step float32) float32 {
	return float32(int(v/step)) * step
}
