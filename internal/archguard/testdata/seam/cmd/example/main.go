package main

import (
	"context"
	"fmt"

	"example.com/formatseam/internal/consumer"
	"example.com/formatseam/internal/formatter"
	"example.com/formatseam/internal/formatter/api"
)

func main() {
	registry := formatter.NewRegistry()
	provider, ok := registry.Lookup(api.Uppercase)
	if !ok {
		return
	}
	fmt.Println(consumer.Format(context.Background(), provider, "Grasp"))
}
