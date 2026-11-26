package manifest

import (
	"errors"
	"fmt"
)

// Device is what choosing a way to run needs to know about this device.
type Device struct {
	Platform string // as manifests name it: linux-arm64, darwin-arm64…
	MemoryMB int    // 0 when unknown
	Node     string // the version of the Node Skalet can run apps with, "" when there is none
}

// Choice is the way a service runs on this device.
type Choice struct {
	Way     Way
	Program string // the native program, a path in the package; "" for Node
}

// ErrStatic means the app has no process: Skalet serves its files.
var ErrStatic = errors.New("a static app has no process")

// Choose takes the first way to run the service that fits the device, or says why none does.
func (m *Manifest) Choose(d Device) (Choice, error) {
	if m.Run.Static != nil {
		return Choice{}, ErrStatic
	}
	reasons := []string{}
	for _, way := range m.Run.Service {
		if way.MinMemoryMB > 0 && d.MemoryMB > 0 && d.MemoryMB < way.MinMemoryMB {
			reasons = append(reasons, fmt.Sprintf("one way needs %d MB of memory", way.MinMemoryMB))
			continue
		}
		if way.Node != nil {
			if d.Node == "" {
				reasons = append(reasons, "one way needs Node, which isn't here")
				continue
			}
			if !AtLeast(d.Node, way.Node.Engine) {
				reasons = append(reasons, "one way needs Node "+way.Node.Engine+", and this is Node "+d.Node)
				continue
			}
			return Choice{Way: way}, nil
		}
		if program, ok := way.Native[d.Platform]; ok {
			return Choice{Way: way, Program: program}, nil
		}
		reasons = append(reasons, "one way has no program for "+d.Platform)
	}
	return Choice{}, fmt.Errorf("%s can't run on this device: %s", m.Name, joinReasons(reasons))
}

func joinReasons(reasons []string) string {
	out := ""
	for i, reason := range reasons {
		if i > 0 {
			out += "; "
		}
		out += reason
	}
	return out
}
