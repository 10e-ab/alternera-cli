package cmd

import (
	"fmt"
	"slices"

	"github.com/spf13/cobra"
)

// envCommands adds to envs what the generic verbs do not: reorder.
func (a *app) envCommands(c *cobra.Command) {
	c.AddCommand(&cobra.Command{
		Use:   "reorder NAME...",
		Short: "Put environments first, in the order given; the rest keep theirs after them",
		Long: "The order is the one promotion follows: a release promoted goes to the next\n" +
			"environment that takes releases, and the default environment comes after all.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			base, cl, err := a.tenantPath("/environments")
			if err != nil {
				return err
			}
			rows, err := cl.List(base, nil)
			if err != nil {
				return err
			}
			var ids []string
			for _, ref := range args {
				rec, err := findRecord(cl, base, "name", ref)
				if err != nil {
					return fmt.Errorf("environment %s: %w", ref, err)
				}
				if slices.Contains(ids, rec.ID) {
					return usagef("%s is named twice", ref)
				}
				ids = append(ids, rec.ID)
			}
			// The list comes in the current order.
			for _, r := range rows {
				if !slices.Contains(ids, r.ID) {
					ids = append(ids, r.ID)
				}
			}
			var out any
			if err := cl.PlainJSONAPI("POST", base+"/reorder", map[string]any{"ids": ids}, &out); err != nil {
				return err
			}
			names := map[string]string{}
			for _, r := range rows {
				names[r.ID] = nameOf(r, "name")
			}
			ordered := make([]map[string]any, len(ids))
			for i, id := range ids {
				ordered[i] = map[string]any{"position": i + 1, "name": names[id], "id": id}
			}
			return a.print(ordered, []string{"position", "name"})
		},
	})
}
