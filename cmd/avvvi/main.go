package main

import (
	"log"

	"github.com/egoist/mygo"

	"avvvi/internal/control"
	"avvvi/internal/live"
	"avvvi/internal/ui/windows"
)

func main() {
	// Lock into Per-Monitor DPI Aware v2 so Windows display scaling never crops or blurs projection outputs.
	live.EnablePerMonitorDPIAware()

	state := windows.NewStudioStateEmpty()
	manager := windows.NewWindowManager(state)
	rpcServer := control.NewServer(state, "")

	if err := rpcServer.Start(); err != nil {
		log.Printf("pvvviutls: control RPC server unavailable (%v)", err)
	}

	mygo.App.WhenReady(func() {
		mygo.Theme.SetSource(mygo.ThemeDark)
		manager.OpenAll()
	})

	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		state.FlushAutoSave()
		rpcServer.Close()
		manager.SaveLayout()
		state.Exporter.Cancel()
		state.Supervisor.ShutdownAll()
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
