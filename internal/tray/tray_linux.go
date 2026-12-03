//go:build linux

package tray

import (
	"sync"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"
)

const (
	sniObjectPath  = "/StatusNotifierItem"
	menuObjectPath = "/MenuBar"
	sniInterface   = "org.kde.StatusNotifierItem"
	menuInterface  = "com.canonical.dbusmenu"
	watcherService = "org.kde.StatusNotifierWatcher"
	watcherPath    = "/StatusNotifierWatcher"
)

type platformTray struct {
	conn     *dbus.Conn
	props    *prop.Properties
	revision uint32
	mu       sync.Mutex
}

type dbusMenuLayout struct {
	ID       int32
	Props    map[string]dbus.Variant
	Children []dbus.Variant
}

type dbusMenuItemProps struct {
	ID    int32
	Props map[string]dbus.Variant
}

type sniItem struct {
	m *Manager
}

func (s *sniItem) Activate(x, y int32) *dbus.Error {
	s.m.triggerShowWindow()
	return nil
}

func (s *sniItem) SecondaryActivate(x, y int32) *dbus.Error {
	s.m.triggerShowWindow()
	return nil
}

func (s *sniItem) ContextMenu(x, y int32) *dbus.Error {
	return nil
}

func (s *sniItem) Scroll(delta int32, orientation string) *dbus.Error {
	return nil
}

type dbusMenu struct {
	m *Manager
}

func (d *dbusMenu) GetLayout(parentID int32, recursionDepth int32, propertyNames []string) (uint32, dbusMenuLayout, *dbus.Error) {
	d.m.platform.mu.Lock()
	rev := d.m.platform.revision
	d.m.platform.mu.Unlock()

	running, addr := d.m.currentProxyState()

	showItem := dbusMenuLayout{
		ID: menuIDShow,
		Props: map[string]dbus.Variant{
			"label":   dbus.MakeVariant("Show Window"),
			"enabled": dbus.MakeVariant(true),
			"visible": dbus.MakeVariant(true),
		},
	}
	proxyItem := dbusMenuLayout{
		ID: menuIDToggleProxy,
		Props: map[string]dbus.Variant{
			"label":        dbus.MakeVariant(FormatProxyMenuLabel(running, addr)),
			"enabled":      dbus.MakeVariant(true),
			"visible":      dbus.MakeVariant(true),
			"toggle-type":  dbus.MakeVariant("checkmark"),
			"toggle-state": dbus.MakeVariant(boolToInt(running)),
		},
	}
	sepItem := dbusMenuLayout{
		ID: menuIDSeparator,
		Props: map[string]dbus.Variant{
			"type":    dbus.MakeVariant("separator"),
			"visible": dbus.MakeVariant(true),
		},
	}
	quitItem := dbusMenuLayout{
		ID: menuIDQuit,
		Props: map[string]dbus.Variant{
			"label":   dbus.MakeVariant("Quit"),
			"enabled": dbus.MakeVariant(true),
			"visible": dbus.MakeVariant(true),
		},
	}

	root := dbusMenuLayout{
		ID: 0,
		Props: map[string]dbus.Variant{
			"children-display": dbus.MakeVariant("submenu"),
		},
		Children: []dbus.Variant{
			dbus.MakeVariant(showItem),
			dbus.MakeVariant(proxyItem),
			dbus.MakeVariant(sepItem),
			dbus.MakeVariant(quitItem),
		},
	}
	return rev, root, nil
}

func (d *dbusMenu) GetGroupProperties(ids []int32, propertyNames []string) ([]dbusMenuItemProps, *dbus.Error) {
	running, addr := d.m.currentProxyState()
	res := make([]dbusMenuItemProps, 0, len(ids))
	for _, id := range ids {
		switch id {
		case menuIDShow:
			res = append(res, dbusMenuItemProps{
				ID: id,
				Props: map[string]dbus.Variant{
					"label":   dbus.MakeVariant("Show Window"),
					"enabled": dbus.MakeVariant(true),
					"visible": dbus.MakeVariant(true),
				},
			})
		case menuIDToggleProxy:
			res = append(res, dbusMenuItemProps{
				ID: id,
				Props: map[string]dbus.Variant{
					"label":        dbus.MakeVariant(FormatProxyMenuLabel(running, addr)),
					"enabled":      dbus.MakeVariant(true),
					"visible":      dbus.MakeVariant(true),
					"toggle-type":  dbus.MakeVariant("checkmark"),
					"toggle-state": dbus.MakeVariant(boolToInt(running)),
				},
			})
		case menuIDQuit:
			res = append(res, dbusMenuItemProps{
				ID: id,
				Props: map[string]dbus.Variant{
					"label":   dbus.MakeVariant("Quit"),
					"enabled": dbus.MakeVariant(true),
					"visible": dbus.MakeVariant(true),
				},
			})
		}
	}
	return res, nil
}

func (d *dbusMenu) GetProperty(id int32, name string) (dbus.Variant, *dbus.Error) {
	running, addr := d.m.currentProxyState()
	if id == menuIDToggleProxy && name == "label" {
		return dbus.MakeVariant(FormatProxyMenuLabel(running, addr)), nil
	}
	return dbus.MakeVariant(""), nil
}

func (d *dbusMenu) Event(id int32, eventID string, data dbus.Variant, timestamp uint32) *dbus.Error {
	if eventID != "clicked" {
		return nil
	}
	switch id {
	case menuIDShow:
		d.m.triggerShowWindow()
	case menuIDToggleProxy:
		d.m.triggerToggleProxy()
	case menuIDQuit:
		d.m.triggerQuit()
	}
	return nil
}

func (d *dbusMenu) AboutToShow(id int32) (bool, *dbus.Error) {
	return false, nil
}

func boolToInt(b bool) int32 {
	if b {
		return 1
	}
	return 0
}

func (m *Manager) startPlatform() (ok bool) {
	defer func() {
		if r := recover(); r != nil {
			ok = false
		}
	}()

	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return false
	}

	// Verify StatusNotifierWatcher is available (may be absent on minimal Wayland).
	var hasWatcher bool
	if err := conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, watcherService).Store(&hasWatcher); err != nil || !hasWatcher {
		_ = conn.Close()
		return false
	}

	item := &sniItem{m: m}
	if err := conn.Export(item, sniObjectPath, sniInterface); err != nil {
		_ = conn.Close()
		return false
	}

	menu := &dbusMenu{m: m}
	if err := conn.Export(menu, menuObjectPath, menuInterface); err != nil {
		_ = conn.Close()
		return false
	}

	running, addr := m.currentProxyState()
	propsSpec := map[string]map[string]*prop.Prop{
		sniInterface: {
			"Category":   {Value: "ApplicationStatus", Writable: false, Emit: prop.EmitTrue},
			"Id":         {Value: "airoute", Writable: false, Emit: prop.EmitTrue},
			"Title":      {Value: FormatTooltip(running, addr), Writable: false, Emit: prop.EmitTrue},
			"Status":     {Value: "Active", Writable: false, Emit: prop.EmitTrue},
			"IconName":   {Value: "network-workgroup", Writable: false, Emit: prop.EmitTrue},
			"ItemIsMenu": {Value: false, Writable: false, Emit: prop.EmitTrue},
			"Menu":       {Value: dbus.ObjectPath(menuObjectPath), Writable: false, Emit: prop.EmitTrue},
		},
	}
	props, err := prop.Export(conn, sniObjectPath, propsSpec)
	if err != nil {
		_ = conn.Close()
		return false
	}

	_ = conn.Export(introspect.NewIntrospectable(&introspect.Node{
		Name: sniObjectPath,
		Interfaces: []introspect.Interface{
			introspect.IntrospectData,
			prop.IntrospectData,
			{Name: sniInterface, Methods: introspect.Methods(item)},
		},
	}), sniObjectPath, "org.freedesktop.DBus.Introspectable")

	names := conn.Names()
	if len(names) == 0 {
		_ = conn.Close()
		return false
	}
	busName := names[0]

	watcher := conn.Object(watcherService, watcherPath)
	if err := watcher.Call(watcherService+".RegisterStatusNotifierItem", 0, busName).Err; err != nil {
		_ = conn.Close()
		return false
	}

	m.platform.mu.Lock()
	m.platform.conn = conn
	m.platform.props = props
	m.platform.revision = 1
	m.platform.mu.Unlock()

	return true
}

func (m *Manager) updatePlatform(running bool, addr string) {
	m.platform.mu.Lock()
	conn := m.platform.conn
	props := m.platform.props
	m.platform.revision++
	rev := m.platform.revision
	m.platform.mu.Unlock()

	if conn == nil {
		return
	}
	if props != nil {
		props.SetMust(sniInterface, "Title", FormatTooltip(running, addr))
	}
	_ = conn.Emit(menuObjectPath, menuInterface+".LayoutUpdated", rev, int32(0))
	_ = conn.Emit(sniObjectPath, sniInterface+".NewToolTip")
}

func (m *Manager) stopPlatform() {
	m.platform.mu.Lock()
	conn := m.platform.conn
	m.platform.conn = nil
	m.platform.props = nil
	m.platform.mu.Unlock()

	if conn != nil {
		_ = conn.Close()
	}
}
