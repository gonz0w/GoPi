package codevium

// Synthetic holdouts. Only Goal, solveSource and rules() enter the model request.
// The first example is the initial check. The others discriminate against
// leaving the original identity function in place.
type holdoutCase struct {
	ID, Class, Level, Goal, Rule string
	Inputs, Want                 [4]int
}

func (c holdoutCase) rules() string {
	return "package main\n" + c.Rule + "\nfunc LegacyLimit() int { return 93 }\n"
}

var holdouts = []holdoutCase{
	{"buffer", "capacity", "easy", "Return spare slots after reserving n slots in Capacity. Return zero if overfull. Inputs are nonnegative.", "func Capacity() int { return 18 }", [4]int{9, 0, 18, 22}, [4]int{9, 18, 0, 0}},
	{"splice", "capacity", "medium", "Count joins between cable sections needed for n meters. A section holds SectionSize meters. Nonpositive lengths need no joins.", "func SectionSize() int { return 8 }", [4]int{0, 8, 9, 24}, [4]int{0, 0, 1, 2}},
	{"queue", "capacity", "medium", "Return the number of items in the last occupied row for n items arranged by RowSize. Return zero for n below one.", "func RowSize() int { return 6 }", [4]int{3, 6, 13, -1}, [4]int{3, 6, 1, 0}},
	{"spill", "capacity", "hard", "Fill tanks of TankSize in order with n liters. After every full tank consume one extra liter as loss if available. Return the amount in the unfinished tank. Return zero for n below one.", "func TankSize() int { return 5 }", [4]int{2, 5, 6, 16}, [4]int{2, 0, 0, 4}},
	{"deposit", "ledger", "easy", "Return the portion of a nonnegative deposit n within the remaining Limit after Used.", "func Limit() int {return 25};func Used() int {return 17}", [4]int{4, 8, 9, 80}, [4]int{4, 8, 8, 8}},
	{"interest", "ledger", "medium", "Return interest only on positive balances n at Rate percent, rounded to the nearest whole unit with ties up.", "func Rate() int {return 5}", [4]int{0, 10, 29, -20}, [4]int{0, 1, 1, 0}},
	{"cash", "ledger", "medium", "Round a signed amount n toward zero to a multiple of Coin.", "func Coin() int {return 5}", [4]int{10, 14, -14, -3}, [4]int{10, 10, -10, 0}},
	{"refund", "ledger", "hard", "For n purchased units, every Group-th unit is free. Refund half the paid total rounded down. Return zero for nonpositive n.", "func Group() int {return 4};func Price() int {return 7}", [4]int{0, 3, 4, 9}, [4]int{0, 10, 10, 24}},
	{"rest", "schedule", "easy", "Return mandatory break minutes after n completed shifts. After each positive multiple of Cycle shifts add Pause minutes. Negative n counts as zero.", "func Cycle() int {return 3};func Pause() int {return 20}", [4]int{0, 2, 3, 7}, [4]int{0, 0, 20, 40}},
	{"window", "schedule", "medium", "Return minutes until the next departure at a strictly later multiple of Interval. Time n may be negative.", "func Interval() int {return 10}", [4]int{5, 0, -3, 29}, [4]int{5, 10, 3, 1}},
	{"week", "schedule", "medium", "Count working days among the first n days starting on Monday. Only the first WorkDays of each seven are working days. Nonpositive n gives zero.", "func WorkDays() int {return 5}", [4]int{4, 7, 13, -3}, [4]int{4, 5, 10, 0}},
	{"rotate", "schedule", "hard", "Return cumulative run time through n cycles. Odd cycles cost Fast minutes and even cycles cost Slow minutes, starting at cycle one. Every third cycle is skipped without shifting parity. Return zero if n is negative.", "func Fast() int {return 2};func Slow() int {return 5}", [4]int{0, 3, 6, 8}, [4]int{0, 7, 14, 21}},
	{"mask", "encoding", "easy", "Return the bits of n selected by Mask.", "func Mask() int {return 10}", [4]int{2, 7, 15, 16}, [4]int{2, 2, 10, 0}},
	{"swap", "encoding", "medium", "Swap the upper and lower half of the low byte of n. Discard all higher bits. Width is the bit count of each half.", "func Width() uint {return 4}", [4]int{17, 1, 171, 257}, [4]int{17, 16, 186, 16}},
	{"checksum", "encoding", "medium", "Return the sum of the base Radix digits of the absolute value of n.", "func Radix() int {return 5}", [4]int{3, 25, -14, 49}, [4]int{3, 1, 6, 9}},
	{"runs", "encoding", "hard", "Count contiguous runs of ones in the low Bits bits of n. Ignore higher bits.", "func Bits() uint {return 8}", [4]int{1, 7, 170, 263}, [4]int{1, 1, 4, 1}},
	{"trim", "signal", "easy", "Pass through n when its magnitude is at least Threshold. Otherwise return zero.", "func Threshold() int {return 4}", [4]int{7, -4, 3, -2}, [4]int{7, -4, 0, 0}},
	{"fold", "signal", "medium", "For nonnegative n return a triangle wave rising from zero to Peak by ones and falling back to zero, repeating without duplicate endpoints.", "func Peak() int {return 6}", [4]int{4, 6, 8, 13}, [4]int{4, 6, 4, 1}},
	{"decay", "signal", "medium", "Count how many integer halvings toward zero it takes until the magnitude of n is at most Floor.", "func Floor() int {return 3}", [4]int{0, 3, 8, -32}, [4]int{0, 0, 2, 4}},
	{"sample", "signal", "hard", "For n nonnegative samples numbered from zero, count the samples divisible by exactly one of Left and Right.", "func Left() int {return 2};func Right() int {return 3}", [4]int{0, 1, 7, 13}, [4]int{0, 0, 3, 6}},
}
