package server

import (
	"context"

	"skalet.app/skalet/internal/apps"
	"skalet.app/skalet/internal/door"
	"skalet.app/skalet/internal/version"
)

// openApps opens the installed apps, their API on the launcher, and their lan fronts with the LAN switch.
func (s *Server) openApps(ctx context.Context) error {
	m, err := apps.Open(ctx, apps.Options{Data: s.Data, Account: s.Account, Version: version.Version,
		Name: func() string { return s.Settings.Get().Name }, Hosts: s.Hosts, LANHost: firstLAN})
	if err != nil {
		return err
	}
	s.Apps = m
	apps.Routes(s.Launcher, m)
	s.OnLAN(m.SetLAN)
	return nil
}

func (s *Server) doorApps(host string) []door.App {
	if s.Apps == nil {
		return nil
	}
	return s.Apps.DoorApps(host)
}

// firstLAN is this device's first address on its network, or "" when it has none.
func firstLAN() string {
	if lan := lanAddresses(); len(lan) > 0 {
		return lan[0]
	}
	return ""
}
