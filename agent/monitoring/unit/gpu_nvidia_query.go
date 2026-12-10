package monitoring

import (
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// A GPU host answered every report with "nvidia-smi -q -x". Measured on an
// RTX 5070 Ti (Windows, nested ssh), 10 runs of that command cost 1.25 s of
// process time, while 10 runs of the five fields this Agent actually reports
// cost 0.23 s -- 5.4x less for the same numbers. The fast path is tried first
// and the XML path stays as the fallback: an old driver that does not know
// --query-gpu, or a field that reads N/A, must still produce a value.
const nvidiaQueryFields = "name,memory.total,memory.used,utilization.gpu,temperature.gpu"

// nvidiaQueryLineSeparator is the line break in the CSV output.
const nvidiaQueryLineSeparator = string(rune(10))

// nvidiaSMIExec is a seam; tests replace it to avoid running nvidia-smi.
var nvidiaSMIExec = func(bin string, args ...string) ([]byte, error) {
	cmd := exec.Command(bin, args...)
	return cmd.Output()
}

// parseNvidiaQuery parses --query-gpu=... --format=csv,noheader,nounits.
// memory.total and memory.used are MiB in that output and bytes everywhere else
// in this package.
func parseNvidiaQuery(out []byte) ([]NVIDIAGPUInfo, error) {
	var infos []NVIDIAGPUInfo
	for _, line := range strings.Split(strings.TrimSpace(string(out)), nvidiaQueryLineSeparator) {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Split(line, ",")
		if len(fields) != 5 {
			return nil, fmt.Errorf("nvidia-smi query returned %d fields, want 5", len(fields))
		}
		for i := range fields {
			fields[i] = strings.TrimSpace(fields[i])
		}
		if fields[0] == "" || fields[0] == "N/A" {
			return nil, errors.New("nvidia-smi query returned no product name")
		}
		memTotal, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("nvidia-smi query memory.total: %w", err)
		}
		memUsed, err := strconv.ParseUint(fields[2], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("nvidia-smi query memory.used: %w", err)
		}
		utilization, err := strconv.ParseFloat(fields[3], 64)
		if err != nil {
			return nil, fmt.Errorf("nvidia-smi query utilization.gpu: %w", err)
		}
		temperature, err := strconv.ParseUint(fields[4], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("nvidia-smi query temperature.gpu: %w", err)
		}
		infos = append(infos, NVIDIAGPUInfo{
			Name:        fields[0],
			MemoryTotal: memTotal * 1024 * 1024,
			MemoryUsed:  memUsed * 1024 * 1024,
			Utilization: utilization,
			Temperature: temperature,
		})
	}
	if len(infos) == 0 {
		return nil, errors.New("nvidia-smi query returned no devices")
	}
	return infos, nil
}

// pollNvidiaQuery runs the cheap query. ok=false means "use the XML path".
func pollNvidiaQuery(bin string) ([]NVIDIAGPUInfo, bool) {
	out, err := nvidiaSMIExec(bin, "--query-gpu="+nvidiaQueryFields, "--format=csv,noheader,nounits")
	if err != nil {
		return nil, false
	}
	infos, err := parseNvidiaQuery(out)
	if err != nil {
		return nil, false
	}
	return infos, true
}
