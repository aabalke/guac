package rast

import "math"

var (
	Discard     = Color{}
	Transparent = Color{}
	Black       = Color{0, 0, 0, 1}
	White       = Color{1, 1, 1, 1}
)

// Color uses range 0..1
type Color struct{ R, G, B, A float32 }

func (a Color) Add(b Color) Color {
	return Color{a.R + b.R, a.G + b.G, a.B + b.B, a.A + b.A}
}

func (a Color) MulScalar(b float32) Color {
	return Color{a.R * b, a.G * b, a.B * b, a.A * b}
}

type (
	Triangle struct{ V1, V2, V3 Vertex }
	Quad     struct{ V1, V2, V3, V4 Vertex }
)

func NewTriangle(v1, v2, v3 Vertex) *Triangle { return &Triangle{v1, v2, v3} }
func NewQuad(v1, v2, v3, v4 Vertex) *Quad     { return &Quad{v1, v2, v3, v4} }

type Vector struct {
	X, Y, Z float32
}

func (a Vector) Dot(b Vector) float32 {
	return a.X*b.X + a.Y*b.Y + a.Z*b.Z
}

func (a Vector) Add(b Vector) Vector {
	return Vector{a.X + b.X, a.Y + b.Y, a.Z + b.Z}
}

func (a Vector) Sub(b Vector) Vector {
	return Vector{a.X - b.X, a.Y - b.Y, a.Z - b.Z}
}

func (a Vector) MulScalar(b float32) Vector {
	return Vector{a.X * b, a.Y * b, a.Z * b}
}

func (a Vector) Min(b Vector) Vector {
	return Vector{
		float32(math.Min(float64(a.X), float64(b.X))),
		float32(math.Min(float64(a.Y), float64(b.Y))),
		float32(math.Min(float64(a.Z), float64(b.Z))),
	}
}

func (a Vector) Max(b Vector) Vector {
	return Vector{
		float32(math.Max(float64(a.X), float64(b.X))),
		float32(math.Max(float64(a.Y), float64(b.Y))),
		float32(math.Max(float64(a.Z), float64(b.Z))),
	}
}

func (a Vector) Floor() Vector {
	return Vector{
		float32(math.Floor(float64(a.X))),
		float32(math.Floor(float64(a.Y))),
		float32(math.Floor(float64(a.Z))),
	}
}

func (a Vector) Ceil() Vector {
	return Vector{
		float32(math.Ceil(float64(a.X))),
		float32(math.Ceil(float64(a.Y))),
		float32(math.Ceil(float64(a.Z))),
	}
}

type VectorW struct {
	X, Y, Z, W float32
}

func (a VectorW) Vector() Vector {
	return Vector{a.X, a.Y, a.Z}
}

func (a VectorW) Outside() bool {
	x, y, z, w := a.X, a.Y, a.Z, a.W
	return x < -w || x > w || y < -w || y > w || z < -w || z > w
}

func (a VectorW) Dot(b VectorW) float32 {
	return a.X*b.X + a.Y*b.Y + a.Z*b.Z + a.W*b.W
}

func (a VectorW) Dot3(b VectorW) float32 {
	return a.X*b.X + a.Y*b.Y + a.Z*b.Z
}

func (a VectorW) Add(b VectorW) VectorW {
	return VectorW{a.X + b.X, a.Y + b.Y, a.Z + b.Z, a.W + b.W}
}

func (a VectorW) Sub(b VectorW) VectorW {
	return VectorW{a.X - b.X, a.Y - b.Y, a.Z - b.Z, a.W - b.W}
}

func (a VectorW) MulScalar(b float32) VectorW {
	return VectorW{a.X * b, a.Y * b, a.Z * b, a.W * b}
}

func (a VectorW) DivScalar(b float32) VectorW {
	return VectorW{a.X / b, a.Y / b, a.Z / b, a.W / b}
}

type Vertex struct {
	Position      VectorW
	WorldPosition VectorW
	Texture       Vector
	Color         Color
	Output        VectorW
	S, T          float32
	NdsTexture    *Texture
}

func (v *Vertex) Outside() bool { return v.Output.Outside() }

func (v *Vertex) CalcTextureVector(w, h int) {
	v.Texture = Vector{X: v.S / float32(w), Y: v.T / float32(h)}
}

func (v *Vertex) InterpolateVertexes(v1, v2, v3 *Vertex, b *VectorW) {
	v.Texture = InterpolateVectors(v1.Texture, v2.Texture, v3.Texture, b)
	v.Color = InterpolateColors(v1.Color, v2.Color, v3.Color, b)
	v.Output = InterpolateVectorWs(v1.Output, v2.Output, v3.Output, b)
}

func InterpolateColors(v1, v2, v3 Color, b *VectorW) Color {
	return Color{
		R: (v1.R*b.X + v2.R*b.Y + v3.R*b.Z) * b.W,
		G: (v1.G*b.X + v2.G*b.Y + v3.G*b.Z) * b.W,
		B: (v1.B*b.X + v2.B*b.Y + v3.B*b.Z) * b.W,
		A: (v1.A*b.X + v2.A*b.Y + v3.A*b.Z) * b.W,
	}
}

func InterpolateVectors(v1, v2, v3 Vector, b *VectorW) Vector {
	return Vector{
		X: (v1.X*b.X + v2.X*b.Y + v3.X*b.Z) * b.W,
		Y: (v1.Y*b.X + v2.Y*b.Y + v3.Y*b.Z) * b.W,
		Z: (v1.Z*b.X + v2.Z*b.Y + v3.Z*b.Z) * b.W,
	}
}

func InterpolateVectorWs(v1, v2, v3 VectorW, b *VectorW) VectorW {
	return VectorW{
		X: (v1.X*b.X + v2.X*b.Y + v3.X*b.Z) * b.W,
		Y: (v1.Y*b.X + v2.Y*b.Y + v3.Y*b.Z) * b.W,
		Z: (v1.Z*b.X + v2.Z*b.Y + v3.Z*b.Z) * b.W,
		W: (v1.W*b.X + v2.W*b.Y + v3.W*b.Z) * b.W,
	}
}

func Barycentric(p1, p2, p3, p Vector) VectorW {
	v0 := p2.Sub(p1)
	v1 := p3.Sub(p1)
	v2 := p.Sub(p1)
	d00 := v0.Dot(v0)
	d01 := v0.Dot(v1)
	d11 := v1.Dot(v1)
	d20 := v2.Dot(v0)
	d21 := v2.Dot(v1)
	d := d00*d11 - d01*d01
	v := (d11*d20 - d01*d21) / d
	w := (d00*d21 - d01*d20) / d
	u := 1 - v - w
	return VectorW{u, v, w, 1}
}
