package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"game-db/internal/backup"
)

const usage = `usage:
  gamedb                  run the server
  gamedb backups          list the backups
  gamedb restore <name>   go back to a backup (stop the server first)`

func runCommand(dataDir string, args []string) int {
	switch {
	case args[0] == "backups" && len(args) == 1:
		list, err := backup.List(dataDir)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if len(list) == 0 {
			fmt.Println("No backups yet.")
			return 0
		}
		for _, b := range list {
			items := "can't be read"
			if n, err := b.Items(); err == nil {
				items = fmt.Sprintf("%d items", n)
			}
			fmt.Printf("%-33s  %s, made %s ago\n", b.Name, items, age(time.Since(b.At)))
		}
		return 0
	case args[0] == "restore" && len(args) == 2:
		res, err := backup.Restore(context.Background(), dataDir, args[1])
		if err != nil {
			fmt.Fprintln(os.Stderr, "Nothing was restored:", err)
			return 1
		}
		fmt.Printf("Restored %s: %d items.\n", args[1], res.Items)
		if res.Saved != "" {
			fmt.Printf("The library as it was before is saved as %s.\n", res.Saved)
		}
		if res.Damaged != "" {
			fmt.Printf("The damaged database was moved to %s.\n", res.Damaged)
		}
		fmt.Println("Start the server again to use it.")
		return 0
	}
	fmt.Fprintln(os.Stderr, usage)
	return 2
}

func age(d time.Duration) string {
	switch {
	case d < 2*time.Hour:
		return fmt.Sprintf("%d minutes", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d hours", int(d.Hours()))
	}
	return fmt.Sprintf("%d days", int(d.Hours()/24))
}
