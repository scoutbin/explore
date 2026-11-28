// Package shapes models simple geometry.
package shapes

import (
	"fmt"
	"math"
)

// Pi is the circle constant used by this package.
const Pi = math.Pi

// Shape is anything with an area.
type Shape interface {
	Area() float64
	Name() string
}

// Circle is a round shape.
type Circle struct {
	Radius float64
}

// Rect is a rectangle.
type Rect struct {
	Width, Height float64
}

// Area returns the area of the circle.
func (c Circle) Area() float64 {
	return Pi * c.Radius * c.Radius
}

// Name returns the shape name.
func (c Circle) Name() string {
	return "circle"
}

// Area returns the area of the rectangle.
func (r *Rect) Area() float64 {
	return r.Width * r.Height
}

// Name returns the shape name.
func (r *Rect) Name() string {
	return "rect"
}

// Describe formats a shape for display.
func Describe(s Shape) string {
	return fmt.Sprintf("%s with area %.2f", s.Name(), s.Area())
}

// Total sums the areas of all shapes.
func Total(shapes []Shape) float64 {
	sum := 0.0
	for _, s := range shapes {
		sum += s.Area()
	}
	return sum
}

type ID int

func helper() string {
	raw := `multi
line`
	return raw + "done" // trailing comment
}
