//go:build !first

package server

// Variant is this build's name, which skalet version prints: the full set, main's own, for people to build and try.
const Variant = "full"

// Parts are the parts this build carries, new for each Skalet: the network (the door and the apps' fronts for guests)
// and the inference endpoints.
func Parts() []*Part { return []*Part{newNetwork(), newInference()} }
