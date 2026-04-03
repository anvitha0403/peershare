package main

import (
	"fmt"

	"github.com/anvitha0403/peershare/repository"
)

func main() {
	db, err := repository.NewSqlLiteDB()
	if err != nil {
		fmt.Println(err, "--------")
	}
	err = db.Init()
	fmt.Println(err, "-----")
	for {}
}
