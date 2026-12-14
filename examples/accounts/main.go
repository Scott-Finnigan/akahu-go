// Command accounts lists account names without printing credentials or balances.
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/Scott-Finnigan/akahu-go"
)

func main() {
	client, err := akahu.NewClient(akahu.Config{AppToken: os.Getenv("AKAHU_APP_TOKEN")})
	if err != nil {
		log.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	accounts, err := client.Accounts.List(ctx, os.Getenv("AKAHU_USER_TOKEN"))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%d connected accounts\n", len(accounts))
	for _, account := range accounts {
		fmt.Printf("%s — %s (%s)\n", account.Connection.Name, account.Name, account.Type)
	}
}
