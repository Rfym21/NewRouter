package guard

import "golang.org/x/sys/cpu"

func dot4AVX2(input, weights *int8, length int, output *[4]int32)

func init() {
	if cpu.X86.HasAVX2 {
		vectorDot4 = dot4AVX2
	}
}
