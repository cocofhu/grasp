package avatar

import (
	"math/rand/v2"
	"slices"
)

// Icon identifies two built-in rendering choices, never user-provided markup.
type Icon struct {
	Shape string `json:"shape"`
	Color string `json:"color"`
}

var shapes = [...]string{"circle", "cloud", "diamond", "spark", "clover", "heart", "bloom", "drop", "capsule", "triangle", "house", "burst", "hexagon"}
var colors = [...]string{"ink", "clay", "red", "orange", "amber", "green", "teal", "blue", "violet", "pink", "slate"}

// Random is sampled once at creation, including for handoffs.
func Random() Icon {
	return Icon{Shape: shapes[rand.IntN(len(shapes))], Color: colors[rand.IntN(len(colors))]}
}

func (a Icon) Valid() bool {
	return slices.Contains(shapes[:], a.Shape) && slices.Contains(colors[:], a.Color)
}
