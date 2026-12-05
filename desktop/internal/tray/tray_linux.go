//go:build linux

package tray

import (
	"context"
	"fmt"
	"log"
	"os"
	"sync"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"

	"clipdav/internal/syncer"
)

const (
	sniObjectPath  = "/StatusNotifierItem"
	menuObjectPath = "/MenuBar"
	sniInterface   = "org.kde.StatusNotifierItem"
	menuInterface  = "com.canonical.dbusmenu"
)

type sniPixmap struct {
	Width  int32
	Height int32
	Data   []byte
}

type sniToolTip struct {
	IconName    string
	IconPixmap  []sniPixmap
	Title       string
	Description string
}

type menuLayoutItem struct {
	ID       int32
	Props    map[string]dbus.Variant
	Children []dbus.Variant
}

type menuGroupProp struct {
	ID    int32
	Props map[string]dbus.Variant
}

type menuEvent struct {
	ID        int32
	EventID   string
	Data      dbus.Variant
	Timestamp uint32
}

type linuxTray struct {
	cb         Callbacks
	mu         sync.Mutex
	conn       *dbus.Conn
	props      *prop.Properties
	state      syncer.State
	statusLine string
	revision   uint32
}

// New returns a D-Bus StatusNotifierItem tray on Linux with graceful headless fallback.
func New(cb Callbacks) Tray {
	return &linuxTray{
		cb:         cb,
		state:      syncer.StateConnected,
		statusLine: "Starting...",
		revision:   1,
	}
}

func (t *linuxTray) UpdateState(state syncer.State, statusLine string) {
	t.mu.Lock()
	t.state = state
	t.statusLine = statusLine
	t.revision++
	rev := t.revision
	conn := t.conn
	props := t.props
	t.mu.Unlock()

	if conn == nil || props == nil {
		return
	}

	w, h, pixels := RenderARGB32(state)
	props.SetMust(sniInterface, "IconPixmap", []sniPixmap{{Width: w, Height: h, Data: pixels}})
	props.SetMust(sniInterface, "ToolTip", sniToolTip{Title: "ClipDav", Description: statusLine})
	_ = conn.Emit(sniObjectPath, sniInterface+".NewIcon")
	_ = conn.Emit(sniObjectPath, sniInterface+".NewToolTip")
	_ = conn.Emit(menuObjectPath, menuInterface+".LayoutUpdated", rev, int32(0))
}

func (t *linuxTray) Run(ctx context.Context) error {
	conn, err := dbus.SessionBus()
	if err != nil {
		log.Printf("D-Bus session bus unavailable (%v); running headless", err)
		<-ctx.Done()
		return nil
	}

	sniSvc := &sniHandler{tray: t}
	menuSvc := &dbusMenuHandler{tray: t}

	if err := conn.Export(sniSvc, sniObjectPath, sniInterface); err != nil {
		log.Printf("D-Bus export StatusNotifierItem failed (%v); running headless", err)
		<-ctx.Done()
		return nil
	}
	if err := conn.Export(menuSvc, menuObjectPath, menuInterface); err != nil {
		log.Printf("D-Bus export dbusmenu failed (%v); running headless", err)
		<-ctx.Done()
		return nil
	}

	w, h, pixels := RenderARGB32(t.state)
	propsSpec := prop.Map{
		sniInterface: {
			"Category":   {Value: "ApplicationStatus", Writable: false, Emit: prop.EmitTrue},
			"Id":         {Value: "clipdav", Writable: false, Emit: prop.EmitTrue},
			"Title":      {Value: "ClipDav", Writable: false, Emit: prop.EmitTrue},
			"Status":     {Value: "Active", Writable: false, Emit: prop.EmitTrue},
			"IconName":   {Value: "", Writable: false, Emit: prop.EmitTrue},
			"IconPixmap": {Value: []sniPixmap{{Width: w, Height: h, Data: pixels}}, Writable: false, Emit: prop.EmitTrue},
			"Menu":       {Value: dbus.ObjectPath(menuObjectPath), Writable: false, Emit: prop.EmitTrue},
			"ItemIsMenu": {Value: true, Writable: false, Emit: prop.EmitTrue},
			"ToolTip":    {Value: sniToolTip{Title: "ClipDav", Description: t.statusLine}, Writable: false, Emit: prop.EmitTrue},
		},
		menuInterface: {
			"Version":       {Value: uint32(3), Writable: false, Emit: prop.EmitFalse},
			"TextDirection": {Value: "ltr", Writable: false, Emit: prop.EmitFalse},
			"Status":        {Value: "normal", Writable: false, Emit: prop.EmitFalse},
		},
	}

	props, err := prop.Export(conn, sniObjectPath, propsSpec)
	if err != nil {
		log.Printf("D-Bus export properties failed (%v); running headless", err)
		<-ctx.Done()
		return nil
	}
	if _, err := prop.Export(conn, menuObjectPath, prop.Map{menuInterface: propsSpec[menuInterface]}); err != nil {
		log.Printf("D-Bus export menu properties failed (%v); running headless", err)
	}

	_ = conn.Export(introspect.NewIntrospectable(&introspect.Node{
		Name: sniObjectPath,
		Interfaces: []introspect.Interface{
			introspect.IntrospectData,
			prop.IntrospectData,
			{Name: sniInterface, Methods: introspect.Methods(sniSvc)},
		},
	}), sniObjectPath, "org.freedesktop.DBus.Introspectable")

	_ = conn.Export(introspect.NewIntrospectable(&introspect.Node{
		Name: menuObjectPath,
		Interfaces: []introspect.Interface{
			introspect.IntrospectData,
			prop.IntrospectData,
			{Name: menuInterface, Methods: introspect.Methods(menuSvc)},
		},
	}), menuObjectPath, "org.freedesktop.DBus.Introspectable")

	serviceName := fmt.Sprintf("org.kde.StatusNotifierItem-%d-1", os.Getpid())
	if _, err := conn.RequestName(serviceName, dbus.NameFlagDoNotQueue); err == nil {
		watcher := conn.Object("org.kde.StatusNotifierWatcher", "/StatusNotifierWatcher")
		if call := watcher.Call("org.kde.StatusNotifierWatcher.RegisterStatusNotifierItem", 0, serviceName); call.Err != nil {
			log.Printf("StatusNotifierWatcher unavailable (%v); continuing in background", call.Err)
		}
	}

	t.mu.Lock()
	t.conn = conn
	t.props = props
	t.mu.Unlock()

	<-ctx.Done()
	_ = conn.Close()
	return nil
}

type sniHandler struct {
	tray *linuxTray
}

func (s *sniHandler) Activate(x, y int32) *dbus.Error {
	if s.tray.cb.OnSyncNow != nil {
		go s.tray.cb.OnSyncNow()
	}
	return nil
}

func (s *sniHandler) SecondaryActivate(x, y int32) *dbus.Error {
	if s.tray.cb.OnTogglePause != nil {
		go func() { _ = s.tray.cb.OnTogglePause() }()
	}
	return nil
}

func (s *sniHandler) ContextMenu(x, y int32) *dbus.Error {
	return nil
}

func (s *sniHandler) Scroll(delta int32, orientation string) *dbus.Error {
	return nil
}

type dbusMenuHandler struct {
	tray *linuxTray
}

func (m *dbusMenuHandler) buildItems() []menuLayoutItem {
	m.tray.mu.Lock()
	statusLine := m.tray.statusLine
	m.tray.mu.Unlock()

	paused := m.tray.cb.IsPaused != nil && m.tray.cb.IsPaused()
	autostartOn := m.tray.cb.IsAutostart != nil && m.tray.cb.IsAutostart()

	toggleState := func(b bool) int32 {
		if b {
			return 1
		}
		return 0
	}

	return []menuLayoutItem{
		{
			ID: 1,
			Props: map[string]dbus.Variant{
				"label":   dbus.MakeVariant("Status: " + statusLine),
				"enabled": dbus.MakeVariant(false),
			},
		},
		{
			ID: 2,
			Props: map[string]dbus.Variant{
				"type": dbus.MakeVariant("separator"),
			},
		},
		{
			ID: 3,
			Props: map[string]dbus.Variant{
				"label": dbus.MakeVariant("Sync Now"),
			},
		},
		{
			ID: 4,
			Props: map[string]dbus.Variant{
				"label":        dbus.MakeVariant("Pause Sync"),
				"toggle-type":  dbus.MakeVariant("checkmark"),
				"toggle-state": dbus.MakeVariant(toggleState(paused)),
			},
		},
		{
			ID: 5,
			Props: map[string]dbus.Variant{
				"label":        dbus.MakeVariant("Launch on Startup"),
				"toggle-type":  dbus.MakeVariant("checkmark"),
				"toggle-state": dbus.MakeVariant(toggleState(autostartOn)),
			},
		},
		{
			ID: 6,
			Props: map[string]dbus.Variant{
				"type": dbus.MakeVariant("separator"),
			},
		},
		{
			ID: 7,
			Props: map[string]dbus.Variant{
				"label": dbus.MakeVariant("Open Config File"),
			},
		},
		{
			ID: 8,
			Props: map[string]dbus.Variant{
				"label": dbus.MakeVariant("Reload Config"),
			},
		},
		{
			ID: 9,
			Props: map[string]dbus.Variant{
				"type": dbus.MakeVariant("separator"),
			},
		},
		{
			ID: 10,
			Props: map[string]dbus.Variant{
				"label": dbus.MakeVariant("Quit"),
			},
		},
	}
}

func (m *dbusMenuHandler) GetLayout(parentID, recursionDepth int32, propertyNames []string) (uint32, menuLayoutItem, *dbus.Error) {
	m.tray.mu.Lock()
	rev := m.tray.revision
	m.tray.mu.Unlock()

	items := m.buildItems()
	children := make([]dbus.Variant, 0, len(items))
	if parentID == 0 && recursionDepth != 0 {
		for _, it := range items {
			children = append(children, dbus.MakeVariant(it))
		}
	}

	root := menuLayoutItem{
		ID: 0,
		Props: map[string]dbus.Variant{
			"children-display": dbus.MakeVariant("submenu"),
		},
		Children: children,
	}
	return rev, root, nil
}

func (m *dbusMenuHandler) GetGroupProperties(ids []int32, propertyNames []string) ([]menuGroupProp, *dbus.Error) {
	items := m.buildItems()
	byID := make(map[int32]map[string]dbus.Variant, len(items))
	for _, it := range items {
		byID[it.ID] = it.Props
	}
	res := make([]menuGroupProp, 0, len(ids))
	for _, id := range ids {
		if p, ok := byID[id]; ok {
			res = append(res, menuGroupProp{ID: id, Props: p})
		}
	}
	return res, nil
}

func (m *dbusMenuHandler) GetProperty(id int32, name string) (dbus.Variant, *dbus.Error) {
	for _, it := range m.buildItems() {
		if it.ID == id {
			if v, ok := it.Props[name]; ok {
				return v, nil
			}
		}
	}
	return dbus.MakeVariant(""), nil
}

func (m *dbusMenuHandler) Event(id int32, eventID string, data dbus.Variant, timestamp uint32) *dbus.Error {
	if eventID != "clicked" {
		return nil
	}
	switch id {
	case 3:
		if m.tray.cb.OnSyncNow != nil {
			go m.tray.cb.OnSyncNow()
		}
	case 4:
		if m.tray.cb.OnTogglePause != nil {
			go func() {
				_ = m.tray.cb.OnTogglePause()
				m.tray.UpdateState(m.tray.state, m.tray.statusLine)
			}()
		}
	case 5:
		if m.tray.cb.OnToggleAutostart != nil {
			go func() {
				_, _ = m.tray.cb.OnToggleAutostart()
				m.tray.UpdateState(m.tray.state, m.tray.statusLine)
			}()
		}
	case 7:
		if m.tray.cb.OnOpenConfig != nil {
			go m.tray.cb.OnOpenConfig()
		}
	case 8:
		if m.tray.cb.OnReloadConfig != nil {
			go m.tray.cb.OnReloadConfig()
		}
	case 10:
		if m.tray.cb.OnQuit != nil {
			m.tray.cb.OnQuit()
		}
	}
	return nil
}

func (m *dbusMenuHandler) EventGroup(events []menuEvent) ([]int32, *dbus.Error) {
	for _, ev := range events {
		_ = m.Event(ev.ID, ev.EventID, ev.Data, ev.Timestamp)
	}
	return []int32{}, nil
}

func (m *dbusMenuHandler) AboutToShow(id int32) (bool, *dbus.Error) {
	return true, nil
}

func (m *dbusMenuHandler) AboutToShowGroup(ids []int32) ([]int32, []int32, *dbus.Error) {
	return ids, []int32{}, nil
}
