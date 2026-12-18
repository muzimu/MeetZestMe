package main

import (
	"log"

	"github.com/muzimu/MeetZestMe/internal/app"
)

func main() {
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
