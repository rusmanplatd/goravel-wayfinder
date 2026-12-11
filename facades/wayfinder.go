package facades

import (
	"log"

	wayfinder "github.com/rusmanplatd/goravel-wayfinder"
	"github.com/rusmanplatd/goravel-wayfinder/contracts"
)

func Wayfinder() contracts.Wayfinder {
	instance, err := wayfinder.App.Make(wayfinder.Binding)
	if err != nil {
		log.Println(err)
		return nil
	}

	return instance.(contracts.Wayfinder)
}
