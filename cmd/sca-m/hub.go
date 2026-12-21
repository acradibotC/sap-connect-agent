package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/signal"

	"github.com/mark3labs/mcp-go/server"
	"github.com/acradibotC/sap-connect-agent/internal/hub"
	"github.com/spf13/cobra"
)

var hubCmd = &cobra.Command{
	Use:   "hub",
	Short: "One MCP server for every SAP system (the sap-connect plugin)",
	Long: `Serves every SAP system of the user through one MCP server. The systems are
kept in a registry the user edits on a local page (sca-m hub ui), with no
password in it; each system is served by a child sca-m started on first use.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		cmd.SilenceUsage = true
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		pool := hub.NewPool(exe, Version)
		defer pool.Close()
		gui := hub.NewGUIPool(Version)
		defer gui.Close()
		h := &hub.Hub{Pool: pool, GUI: gui, Project: hub.ProjectDir(), UI: &hub.UI{Pool: pool}}
		return server.ServeStdio(h.NewServer(Version))
	},
}

var hubUICmd = &cobra.Command{
	Use:   "ui",
	Short: "Serve the page for adding and editing SAP connections",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		cmd.SilenceUsage = true
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		pool := hub.NewPool(exe, Version)
		defer pool.Close()
		u, err := (&hub.UI{Pool: pool}).Ensure()
		if err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), "Open "+u+" (Ctrl+C to stop).")
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, os.Interrupt)
		<-stop
		return nil
	},
}

var hubGuardCmd = &cobra.Command{
	Use:    "guard",
	Short:  "PreToolUse hook: refuse tool calls that would change the hub's files",
	Args:   cobra.NoArgs,
	Hidden: true,
	RunE: func(cmd *cobra.Command, _ []string) error {
		if deny, reason := hub.GuardDecision(os.Stdin); deny {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(map[string]any{"hookSpecificOutput": map[string]string{
				"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": reason}})
		}
		return nil
	},
}

var hubExcelPictures []int

var hubExcelCmd = &cobra.Command{
	Use:   "excel <file.xlsx>",
	Short: "Turn an Excel design document into text for Claude, one file per sheet",
	Long: `Prints the list of the sheets and the folder with one Markdown file per sheet:
tables from borders, cut lines joined, drawings as elements and arrows. The
workbook is only read. --pictures 3,6 prints those sheets as pictures instead,
which needs Excel on this computer.`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		cmd.SilenceUsage = true
		out, err := hub.ReadWorkbook(cmd.Context(), args[0], Version, hubExcelPictures)
		if err != nil {
			return err
		}
		fmt.Fprint(cmd.OutOrStdout(), out)
		return nil
	},
}

var hubExcelWriteCmd = &cobra.Command{
	Use:   "excel-write <template.xlsx> <folder with sheet files> <new.xlsx>",
	Short: "Make an Excel design document from a template and the text of its sheets",
	Long: `The way back from "hub excel": the folder holds the Markdown files of the sheets
the new workbook shall have, changed as needed. What did not change is copied
from the template cell by cell; the rest is laid out in its style. The result
is read again and compared with the text.`,
	Args: cobra.ExactArgs(3),
	RunE: func(cmd *cobra.Command, args []string) error {
		cmd.SilenceUsage = true
		reps, err := hub.WriteWorkbook(args[0], args[1], args[2])
		if err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		fmt.Fprintln(out, "Written: "+args[2])
		for _, r := range reps {
			fmt.Fprintf(out, "- %s: %d rows; blocks and records kept %d, changed %d, added %d, removed %d\n", r.Sheet, r.Rows, r.Kept, r.Changed, r.Added, r.Removed)
			for _, n := range r.Notes {
				fmt.Fprintln(out, "  ! "+n)
			}
		}
		return nil
	},
}

func init() {
	hubExcelCmd.Flags().IntSliceVar(&hubExcelPictures, "pictures", nil, "sheet numbers to print as pictures")
	hubCmd.AddCommand(hubUICmd, hubGuardCmd, hubExcelCmd, hubExcelWriteCmd)
	rootCmd.AddCommand(hubCmd)
}
