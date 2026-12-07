package search

// BelowFloor: the Delta a tank race gives a set under the threat floor against one at or above it (negative) or the
// other way round (positive), so the floor decides before TMI (spec §6). Far outside any TMI difference; a row at
// -BelowFloor or less is below the floor, never a ranked difference.
const BelowFloor = 1e9

// IsBelowFloor: whether a row's Delta marks a set under the threat floor.
func IsBelowFloor(delta float64) bool { return delta <= -BelowFloor/2 }
