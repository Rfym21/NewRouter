package guard

import "golang.org/x/sys/cpu"

func dot4SDOT(input, weights *int8, length int, output *[4]int32)

func init() {
	if cpu.ARM64.HasASIMDDP {
		vectorDot4 = dot4SDOT
	}
}
