package apt

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

func renderDeb822File(records []string) []byte {
	var b strings.Builder
	for _, rec := range records {
		rec = strings.TrimSpace(rec)
		if rec == "" {
			continue
		}
		b.WriteString(rec)
		if !strings.HasSuffix(rec, "\n") {
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

func renderRelease(cfg Config, now time.Time, files []releaseEntry) []byte {
	sorted := append([]releaseEntry(nil), files...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Path < sorted[j].Path })
	var b strings.Builder
	b.WriteString("Origin: Airgap Mirror\n")
	b.WriteString("Label: Airgap Mirror\n")
	fmt.Fprintf(&b, "Suite: %s\n", cfg.Suite)
	fmt.Fprintf(&b, "Codename: %s\n", cfg.Suite)
	fmt.Fprintf(&b, "Date: %s\n", now.UTC().Format("Mon, 02 Jan 2006 15:04:05 MST"))
	fmt.Fprintf(&b, "Architectures: %s\n", strings.Join(cfg.Architectures, " "))
	fmt.Fprintf(&b, "Components: %s\n", strings.Join(cfg.Components, " "))
	b.WriteString("Acquire-By-Hash: no\n")
	b.WriteString("SHA256:\n")
	for _, f := range sorted {
		fmt.Fprintf(&b, " %s %d %s\n", f.SHA256, f.Size, f.Path)
	}
	return []byte(b.String())
}
