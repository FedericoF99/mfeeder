package cmd

import (
	"fmt"
	"mfeeder/internal/config"
	"mfeeder/internal/sqlite"
	"os"
	"strings"
	"time"
)

func Run() error {
	c, err := parseCmd(os.Args)
	if err != nil {
		return fmt.Errorf("error parsing command: %v\n", err)
	}

	err = run(c)
	if err != nil {
		return fmt.Errorf("error executing %s command: %v\n", c.cmd, err)
	}

	return nil
}

func run(c *cmd) error {
	switch c.cmd {
	case "day":
		return runDay(c)
	case "ex":
		return runEx(c)
	case "get":
		return runGet(c)
	case "help":
		Help()
		return nil
	}
	return fmt.Errorf("unknown command: %v", c.cmd)
}

func runDay(c *cmd) error {
	db, err := sqlite.Init()
	if err != nil {
		return err
	}
	defer db.Close()

	now := time.Now()

	day := now
	if len(c.args) > 0 {
		day, err = reportDate(now, c.args[0])
		if err != nil {
			return err
		}
	}

	report, err := sqlite.GetDay(day, db)
	if err != nil {
		return err
	}

	if len(c.opt) == 0 {
		err = PrintSessions(report.Sessions)
		if err != nil {
			return err
		}
	} else if _, ok := c.opt["p"]; ok {
		err = PrintGroupedByProject(report.Sessions)
		if err != nil {
			return err
		}
	} else if _, ok = c.opt["e"]; ok {
		err = PrintGroupedByExe(report)
		if err != nil {
			return err
		}
	} else {
		fmt.Println("unknown format")
	}

	return nil
}

// MM-DD selects the most recent occurrence, including leap days.
func reportDate(now time.Time, value string) (time.Time, error) {
	parsed, err := time.Parse("01-02", value)
	if err != nil {
		return time.Time{}, err
	}

	for year := now.Year(); ; year-- {
		day := time.Date(year, parsed.Month(), parsed.Day(), 0, 0, 0, 0, now.Location())
		if day.Day() == parsed.Day() && !day.After(now) {
			return day, nil
		}
	}
}

func runEx(c *cmd) error {
	var err error

	if _, ok := c.opt["add"]; ok {
		err = config.AddExclusion(c.opt["add"])
	} else if _, ok = c.opt["rm"]; ok {
		err = config.RmExclusion(c.opt["rm"])
	}

	return err
}

func runGet(c *cmd) error {
	if c.args[0] == "ex" {
		ex, err := config.GetExclusions()
		if err != nil {
			return err
		}
		fmt.Printf("EXCLUSIONS=%s\n", strings.Join(ex, ", "))
		return nil
	}

	return fmt.Errorf("unknown get command: %v", c.args[0])
}
