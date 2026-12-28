// Command pecgen is a small offline PEC model generation tool. It imports previously
// exported capture CSVs, fits them with the internal/pec learning engine, reports the
// fitted components and validation metrics, and — only when explicitly asked — persists
// an accepted model into config.json. It never activates PEC or communicates with
// hardware: it imports only internal/pec (the algorithm) and internal/pecstore (the
// offline config writer), never the mount serial stack.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"time"

	"github.com/nmarsollier/mount_panel/internal/pec"
	"github.com/nmarsollier/mount_panel/internal/pecstore"
)

// siderealDps is the mechanical RA axis rate (deg/s), used only to render periods in
// seconds alongside the canonical axis-degree unit.
const siderealDps = 360.0 / 86164.0905

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "pecgen:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("pecgen", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	device := fs.String("device", "", "mount profile identity (device_id), required")
	firmware := fs.String("firmware", "", "firmware version (audit context, optional)")
	pier := fs.String("pier", "", "restrict to one pier side (east|west)")
	accept := fs.Bool("accept", false, "persist accepted models into config.json")
	config := fs.String("config", "", "config.json path to modify (required with --accept)")
	train := fs.Float64("train", 0.6, "training fraction in (0,1)")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: pecgen --device <id> [--firmware <ver>] [--pier east|west] [--accept --config <path>] [--train <frac>] <csv>...")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *device == "" {
		return fmt.Errorf("--device is required")
	}
	if *pier != "" && *pier != "east" && *pier != "west" {
		return fmt.Errorf("--pier must be east or west")
	}
	if *train <= 0 || *train >= 1 {
		return fmt.Errorf("--train must be in (0,1)")
	}
	if *accept {
		if *config == "" {
			return fmt.Errorf("--config is required with --accept")
		}
		if err := pecstore.ValidateConfig(*config); err != nil {
			return err
		}
	}
	csvFiles := fs.Args()
	if len(csvFiles) == 0 {
		return fmt.Errorf("at least one CSV file is required")
	}

	// Load every interval across the CSVs and fit each independently, keeping the best
	// candidate per pier side (mirroring mount.EvaluatePec's ranking).
	best := map[string]pec.FitResult{}
	bestObs := map[string][]pec.Observation{}
	for _, file := range csvFiles {
		intervals, err := loadFile(file)
		if err != nil {
			return err
		}
		for _, iv := range intervals {
			if len(iv) == 0 {
				continue
			}
			side := iv[0].PierSide
			if side != "east" && side != "west" {
				continue
			}
			if *pier != "" && side != *pier {
				continue
			}
			r := pec.Fit(iv, pec.FitOptions{TrainFraction: *train})
			if cur, ok := best[side]; !ok || better(r, cur) {
				best[side] = r
				bestObs[side] = iv
			}
		}
	}
	if len(best) == 0 {
		return fmt.Errorf("no usable observations for the requested pier side")
	}

	for _, side := range sortedFitKeys(best) {
		printReport(os.Stdout, *device, side, best[side])
	}

	if *accept {
		return acceptModels(*device, *firmware, *config, best, bestObs)
	}
	return nil
}

func loadFile(path string) ([][]pec.Observation, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return pec.ParseCSV(f)
}

// better ranks one fit result over another for a single pier side, mirroring
// mount.betterCandidate: a suitable result beats an unsuitable one; among suitable
// results the higher held-out improvement wins, then more observations; among
// unsuitable results the one with more observations is kept for its reasons.
func better(r, cur pec.FitResult) bool {
	rs, cs := r.Sufficient(), cur.Sufficient()
	if rs != cs {
		return rs
	}
	if rs {
		if r.Improvement != cur.Improvement {
			return r.Improvement > cur.Improvement
		}
		return r.Coverage.Observations > cur.Coverage.Observations
	}
	return r.Coverage.Observations > cur.Coverage.Observations
}

// acceptModels persists each sufficient candidate into config.json, keyed by device then
// pier side. If no suitable model exists it fails explicitly without touching the
// configuration; a non-sufficient side is reported and skipped (never persisted).
func acceptModels(device, firmware, configPath string, best map[string]pec.FitResult, obs map[string][]pec.Observation) error {
	var suitable []string
	for _, side := range sortedFitKeys(best) {
		if best[side].Sufficient() {
			suitable = append(suitable, side)
		} else {
			fmt.Printf("skip %s: insufficient (%v)\n", side, best[side].Reasons)
		}
	}
	if len(suitable) == 0 {
		return fmt.Errorf("--accept: no suitable model to accept (configuration left unchanged)")
	}
	for _, side := range suitable {
		r := best[side]
		var bootID uint32
		if iv := obs[side]; len(iv) > 0 {
			bootID = iv[0].BootID
		}
		model := pec.AcceptedFrom(r, device, firmware, bootID, time.Now().UnixMilli())
		if err := pecstore.UpsertAt(configPath, device, side, model); err != nil {
			return err
		}
		fmt.Printf("accepted %s model for device %q into %s\n", side, device, configPath)
	}
	return nil
}

func printReport(w io.Writer, device, side string, r pec.FitResult) {
	fmt.Fprintf(w, "=== pier side: %s (device %s) ===\n", side, device)
	if !r.Sufficient() {
		fmt.Fprintf(w, "  insufficient evidence: %v\n", r.Reasons)
		return
	}
	fmt.Fprintf(w, "  fundamental: %.4f deg (%.1f s)\n", r.FundamentalDeg, r.FundamentalDeg/siderealDps)
	fmt.Fprintf(w, "  coverage: %d observations, %.2f deg span, %.1f cycles\n",
		r.Coverage.Observations, r.Coverage.SpanDeg, r.Coverage.Cycles)
	fmt.Fprintf(w, "  components: %d\n", len(r.Model.Components))
	for i, c := range r.Model.Components {
		fmt.Fprintf(w, "    [%d] amplitude=%.3f arcsec  period=%.4f deg (%.1f s)  phase=%.4f rad\n",
			i, c.AmplitudeArcsec, c.PeriodDeg, c.PeriodDeg/siderealDps, c.PhaseRad)
	}
	fmt.Fprintf(w, "  training rms: %.3f arcsec\n", r.TrainingRMS)
	fmt.Fprintf(w, "  held-out rms: %.3f arcsec (uncorrected %.3f arcsec)\n",
		r.HeldOutRMS, r.HeldOutBaseRMS)
	fmt.Fprintf(w, "  held-out improvement: %.1f%%\n", r.Improvement*100)
	fmt.Fprintf(w, "  mean drift: %.4f arcsec/deg\n", r.MeanDriftPerDeg)
	fmt.Fprintf(w, "  envelope: %.4f  max gain: %.3f\n", r.Envelope, r.MaxGain)
	fmt.Fprintln(w)
}

func sortedFitKeys(m map[string]pec.FitResult) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
