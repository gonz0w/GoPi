package codevium

import (
	"strings"
	"testing"
)

// Each group starts with a simple example per task. Only the host sees
// these inputs and expectations before the proposal is complete.
func gemmaCases() []roleCase {
	task := func(id, goal string, inputs, want [4]int) roleCase {
		return roleCase{id: id, goal: goal, inputs: inputs, want: want}
	}
	return []roleCase{
		task("signed-floor", "Return the mathematical floor of n divided by 6.", [4]int{13, -1, -12, -13}, [4]int{2, -1, -2, -3}),
		task("signed-ceil", "Return the mathematical ceiling of n divided by 7.", [4]int{14, 15, -8, -7}, [4]int{2, 3, -1, -1}),
		task("signed-tie", "Round n to the nearest multiple of 8. Break ties away from zero.", [4]int{9, 12, -12, -11}, [4]int{8, 16, -16, -8}),
		task("signed-wrap", "Return the unique integer from -4 through 4 congruent to n modulo 9.", [4]int{2, 5, -5, -14}, [4]int{2, -4, 4, 4}),
		task("signed-even", "Round n divided by 2 to the nearest integer. Break ties toward the even integer.", [4]int{6, 5, 7, -5}, [4]int{3, 2, 4, -2}),
		task("signed-band", "Return zero for magnitudes up to 3. Otherwise subtract 3 from the magnitude, cap it at 9 and restore the sign.", [4]int{0, -4, 12, -19}, [4]int{0, -1, 9, -9}),

		task("cost-pack", "Ship n items in crates of 7. Each crate costs 4 and each unused slot costs 1. Return zero for nonpositive n.", [4]int{7, 8, 0, 13}, [4]int{4, 14, 0, 9}),
		task("cost-tier", "Charge 3 each for the first 5 units and 2 each thereafter. Cap the total at 26. Nonpositive n costs zero.", [4]int{3, 6, 11, -1}, [4]int{9, 17, 26, 0}),
		task("cost-free", "Every fifth item is free. Other items cost 6. Subtract 4 once if the subtotal reaches 30. Nonpositive n costs zero.", [4]int{1, 5, 6, 10}, [4]int{6, 24, 26, 44}),
		task("cost-seats", "Seat n guests at tables of 6. Reserve one place for a host at each table except the first. Return tables needed, zero for nonpositive n.", [4]int{2, 6, 11, 12}, [4]int{1, 1, 2, 3}),
		task("cost-bundle", "Buy at least n items at minimum cost. Singles cost 4 and bundles of 3 cost 7. Nonpositive n costs zero.", [4]int{1, 2, 4, 8}, [4]int{4, 7, 11, 21}),
		task("cost-tax", "Add a tax of 15 percent rounded up to positive n. Then round the total down to a multiple of 5. Return zero otherwise.", [4]int{100, 13, 17, -3}, [4]int{115, 15, 20, 0}),

		task("time-clock", "Return the hour on a 12-hour clock after n hours from noon. Use 12 for midnight and noon. Allow negative n.", [4]int{3, 0, -1, -24}, [4]int{3, 12, 11, 12}),
		task("time-shift", "Day zero is Wednesday. Return days until the next Monday strictly after day n. Allow negative n.", [4]int{0, 5, -2, -3}, [4]int{5, 7, 7, 1}),
		task("time-bus", "Buses depart at minutes 3, 13, 23 and so on. Return wait from nonnegative minute n. A bus at n counts.", [4]int{0, 3, 4, 23}, [4]int{3, 0, 9, 0}),
		task("time-rest", "Each task takes 4 minutes. Take a 3 minute break after every fourth task except the last task. Return elapsed minutes for n tasks, zero for nonpositive n.", [4]int{1, 4, 5, 8}, [4]int{4, 16, 23, 35}),
		task("time-year", "Return the number of days in February of positive Gregorian year n. Return zero for invalid years.", [4]int{2023, 1900, 2000, 0}, [4]int{28, 28, 29, 0}),
		task("time-overlap", "An event lasts 7 minutes from minute n. Return minutes it overlaps the interval from minute 5 inclusive to 12 exclusive.", [4]int{5, -2, 2, 11}, [4]int{7, 0, 4, 1}),

		task("digit-zero", "Count zero digits in the decimal magnitude of n. Zero has one digit.", [4]int{12, 0, -1010, 100}, [4]int{0, 1, 2, 2}),
		task("digit-reverse", "Reverse the decimal digits of n and preserve its sign. Drop leading zeros in the result.", [4]int{12, -120, 0, 1002}, [4]int{21, -21, 0, 2001}),
		task("digit-alt", "Starting with the units digit of the decimal magnitude of n, alternately add and subtract digits. Return the sum.", [4]int{5, 1234, -92, 101}, [4]int{5, 2, -7, 2}),
		task("digit-rotate", "Rotate the low byte of n left by 3 bits within the byte. Return the unsigned byte value.", [4]int{1, 128, 257, -2}, [4]int{8, 4, 8, 247}),
		task("digit-gray", "Return the Gray code of the low four bits of n. Use the value XOR its right shift by one.", [4]int{0, 15, 16, -2}, [4]int{0, 8, 0, 9}),
		task("digit-flips", "Count unequal adjacent bit pairs within the low 8 bits of n. Include leading zeros. Do not wrap.", [4]int{0, 1, 170, -2}, [4]int{0, 1, 7, 1}),
	}
}

func TestGemmaCases(t *testing.T) {
	cases := gemmaCases()
	if len(cases) != 24 {
		t.Fatal("expected 24 tasks")
	}
	seen := map[string]bool{}
	for _, c := range roleCases {
		seen[c.id] = true
	}
	for i, c := range cases {
		family := []string{"signed", "cost", "time", "digit"}[i/6]
		if !strings.HasPrefix(c.id, family+"-") || seen[c.id] || c.goal == "" || seen[c.goal] {
			t.Fatal("unexpected task", i)
		}
		seen[c.id], seen[c.goal] = true, true
		inputs := map[int]bool{}
		for _, v := range c.inputs {
			inputs[v] = true
		}
		if len(inputs) != 4 || c.inputs == c.want {
			t.Fatal("weak checks", c.id)
		}
	}
}
