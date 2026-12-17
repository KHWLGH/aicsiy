package platform

import "testing"

func TestDesktopMonitorsValidGeometry(t *testing.T) {
	def := DefaultDisplayMonitor()
	if def.Width <= 0 || def.Height <= 0 || def.ResolutionLabel() != "1920 × 1080" {
		t.Fatalf("unexpected DefaultDisplayMonitor: %+v", def)
	}

	mons := DesktopMonitors(0)
	if len(mons) == 0 {
		t.Fatal("DesktopMonitors(0) returned empty slice")
	}
	hasCurrent := false
	for i, m := range mons {
		if m.Index != i+1 {
			t.Errorf("monitor[%d].Index = %d, want %d", i, m.Index, i+1)
		}
		if m.Width <= 0 || m.Height <= 0 {
			t.Errorf("monitor[%d] invalid dimensions %dx%d", i, m.Width, m.Height)
		}
		if m.WorkLeft < 0 || m.WorkTop < 0 || m.WorkRight > m.Width || m.WorkBottom > m.Height || m.WorkLeft > m.WorkRight || m.WorkTop > m.WorkBottom {
			t.Errorf("monitor[%d] invalid work area: %+v", i, m)
		}
		if m.Current {
			hasCurrent = true
		}
	}
	if !hasCurrent {
		t.Errorf("expected at least one Current monitor in %+v", mons)
	}
}
