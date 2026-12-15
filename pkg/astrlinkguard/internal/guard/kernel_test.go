package guard

import (
	"math/rand/v2"
	"testing"
)

func TestDot4MatchesPortable(t *testing.T) {
	random := rand.New(rand.NewPCG(231, 91))
	for _, width := range []int{0, 1, 15, 16, 31, 32, 64, 127, hidden, inter} {
		input, weights := make([]int8, width), make([]int8, 4*width)
		for iteration := range 20 {
			for index := range input {
				input[index] = int8(random.Int())
			}
			for index := range weights {
				weights[index] = int8(random.Int())
			}
			if iteration == 0 {
				for index := range input {
					input[index] = -128
				}
				for index := range weights {
					weights[index] = -128
				}
			}
			var result [4]int32
			dot4(input, weights, &result)
			for index, value := range result {
				want := dot(input, weights[index*width:(index+1)*width])
				if value != want {
					t.Fatalf("width %d column %d: got %d, expected %d", width, index, value, want)
				}
			}
		}
	}
}

func BenchmarkDot4(b *testing.B) {
	input, weights := make([]int8, inter), make([]int8, 4*inter)
	var output [4]int32
	b.Run("portable", func(b *testing.B) {
		for b.Loop() {
			for column := range output {
				output[column] = dot(input, weights[column*inter:(column+1)*inter])
			}
		}
	})
	b.Run("dispatch", func(b *testing.B) {
		for b.Loop() {
			dot4(input, weights, &output)
		}
	})
}
