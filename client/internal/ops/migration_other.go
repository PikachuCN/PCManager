//go:build !windows

package ops

func applyMigrationConfig(MigrationTarget, string, string) error { return nil }
