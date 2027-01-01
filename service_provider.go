package wayfinder

import (
	"fmt"

	"github.com/goravel/framework/contracts/console"
	"github.com/goravel/framework/contracts/foundation"

	"github.com/rusmanplatd/goravel-wayfinder/commands"
	"github.com/rusmanplatd/goravel-wayfinder/contracts"
)

const Binding = "wayfinder"

var App foundation.Application

type ServiceProvider struct{}

func (receiver *ServiceProvider) Register(app foundation.Application) {
	App = app

	app.Bind(Binding, func(app foundation.Application) (any, error) {
		return NewWayfinder(app.MakeConfig(), app.MakeRoute()), nil
	})
}

func (receiver *ServiceProvider) Boot(app foundation.Application) {
	app.Publishes("github.com/rusmanplatd/goravel-wayfinder", map[string]string{
		"setup/config/wayfinder.go": app.ConfigPath("wayfinder.go"),
	})

	resolveWayfinder := func() (contracts.Wayfinder, error) {
		instance, err := app.Make(Binding)
		if err != nil {
			return nil, err
		}
		wf, ok := instance.(contracts.Wayfinder)
		if !ok {
			return nil, fmt.Errorf("wayfinder binding does not implement contracts.Wayfinder")
		}
		return wf, nil
	}

	app.Commands([]console.Command{
		commands.NewGenerate(resolveWayfinder),
		commands.NewPublish(resolveWayfinder),
	})
}
