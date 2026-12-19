package main

import (
	"github.com/ZhijieGears/report/bench/adapt/own"
	"github.com/ZhijieGears/report/bench/footprint/measure"
)

func main() { measure.Run("shaping", own.PrepareShape, own.ShapeRun) }
