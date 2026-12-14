// Package audio runs ffprobe/ffmpeg: read tags, find silence at the start
// and end, encode to M4A (AAC) with tags and cover, make square covers.
package audio

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// Tool runs ffmpeg, ffprobe and aubiotrack.
type Tool struct {
	FFmpeg     string
	FFprobe    string
	Aubiotrack string // "" when not installed: no tempo analysis
}

// Probe is the result of ffprobe.
type Probe struct {
	DurationMs int
	Title      string
	Artist     string
	Album      string
	Genre      string
	HasCover   bool // attached picture stream
	HasAudio   bool
	Codec      string // of the audio stream: aac, opus, mp3, flac, …
	Kbps       int    // bitrate of the audio stream (or the file), 0 when unknown
	SampleRate int    // Hz
}

// Probe reads duration and tags of a file.
func (t *Tool) Probe(ctx context.Context, path string) (*Probe, error) {
	out, err := exec.CommandContext(ctx, t.FFprobe, "-v", "error", "-print_format", "json",
		"-show_format", "-show_streams", path).Output()
	if err != nil {
		return nil, fmt.Errorf("ffprobe: %w", exitErr(err))
	}
	var res struct {
		Format struct {
			Duration string            `json:"duration"`
			BitRate  string            `json:"bit_rate"`
			Tags     map[string]string `json:"tags"`
		} `json:"format"`
		Streams []struct {
			CodecType   string         `json:"codec_type"`
			CodecName   string         `json:"codec_name"`
			BitRate     string         `json:"bit_rate"`
			SampleRate  string         `json:"sample_rate"`
			Disposition map[string]int `json:"disposition"`
			Tags        map[string]string
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &res); err != nil {
		return nil, err
	}
	p := &Probe{}
	if d, err := strconv.ParseFloat(res.Format.Duration, 64); err == nil {
		p.DurationMs = int(d * 1000)
	}
	tag := func(name string) string {
		for k, v := range res.Format.Tags {
			if strings.EqualFold(k, name) {
				return strings.TrimSpace(v)
			}
		}
		// Ogg/Opus keep tags on the stream
		for _, s := range res.Streams {
			for k, v := range s.Tags {
				if strings.EqualFold(k, name) {
					return strings.TrimSpace(v)
				}
			}
		}
		return ""
	}
	p.Title, p.Artist, p.Album, p.Genre = tag("title"), tag("artist"), tag("album"), tag("genre")
	for _, s := range res.Streams {
		switch {
		case s.CodecType == "audio":
			if !p.HasAudio {
				p.Codec = s.CodecName
				p.Kbps = kbps(s.BitRate)
				p.SampleRate, _ = strconv.Atoi(s.SampleRate)
			}
			p.HasAudio = true
		case s.CodecType == "video" && s.Disposition["attached_pic"] == 1:
			p.HasCover = true
		}
	}
	if p.Kbps == 0 { // Opus/WebM streams name no bitrate: the file's
		p.Kbps = kbps(res.Format.BitRate)
	}
	return p, nil
}

// kbps converts a bitrate in bit/s ("128000") to kbit/s.
func kbps(s string) int {
	v, err := strconv.Atoi(s)
	if err != nil || v <= 0 {
		return 0
	}
	return (v + 500) / 1000
}

var (
	silenceStartRe = regexp.MustCompile(`silence_start: (-?[0-9.]+)`)
	silenceEndRe   = regexp.MustCompile(`silence_end: (-?[0-9.]+)`)
)

// Trim is the part of a file to keep, in milliseconds.
type Trim struct {
	StartMs int
	EndMs   int // 0 = until the end
}

// DetectSilence finds silence at the start and the end of a file. Silence in
// the middle is ignored. thresholdDB is e.g. -50, minSeconds e.g. 0.5.
func (t *Tool) DetectSilence(ctx context.Context, path string, durationMs int, thresholdDB, minSeconds float64) (Trim, error) {
	cmd := exec.CommandContext(ctx, t.FFmpeg, "-hide_banner", "-nostats", "-i", path, "-vn",
		"-af", fmt.Sprintf("silencedetect=noise=%gdB:d=%g", thresholdDB, minSeconds), "-f", "null", "-")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return Trim{}, fmt.Errorf("ffmpeg silencedetect: %w: %s", err, tail(stderr.String()))
	}
	return parseSilence(stderr.String(), durationMs), nil
}

// parseSilence turns silencedetect output into the part to keep.
func parseSilence(log string, durationMs int) Trim {
	type period struct{ start, end float64 } // end < 0: until end of file
	var list []period
	for _, line := range strings.Split(log, "\n") {
		if m := silenceStartRe.FindStringSubmatch(line); m != nil {
			v, _ := strconv.ParseFloat(m[1], 64)
			list = append(list, period{start: v, end: -1})
		}
		if m := silenceEndRe.FindStringSubmatch(line); m != nil && len(list) > 0 {
			v, _ := strconv.ParseFloat(m[1], 64)
			list[len(list)-1].end = v
		}
	}
	dur := float64(durationMs) / 1000
	var trim Trim
	const edge = 0.05 // seconds: a period touching the start/end
	for _, p := range list {
		if p.start <= edge && p.end > 0 {
			trim.StartMs = int(p.end * 1000)
		}
		if p.end < 0 || (dur > 0 && p.end >= dur-edge) {
			trim.EndMs = int(p.start * 1000)
		}
	}
	// keep a short fade-in/out of 100 ms; never cut away more than half
	if trim.StartMs > 0 {
		trim.StartMs = max(0, trim.StartMs-100)
	}
	if trim.EndMs > 0 {
		trim.EndMs += 100
		if durationMs > 0 && trim.EndMs >= durationMs {
			trim.EndMs = 0
		}
	}
	keep := durationMs
	if trim.EndMs > 0 {
		keep = trim.EndMs
	}
	if durationMs > 0 && keep-trim.StartMs < durationMs/2 {
		return Trim{}
	}
	return trim
}

// Tags are written into the encoded file.
type Tags struct {
	Title  string
	Artist string
	Album  string
	Genre  string
}

// Encode converts in to an M4A file (AAC 256 kbit/s), keeps only the trimmed
// part, writes tags and embeds cover (a JPEG, may be "").
func (t *Tool) Encode(ctx context.Context, in, out string, trim Trim, tags Tags, cover string) error {
	args := []string{"-hide_banner", "-nostats", "-y"}
	if trim.StartMs > 0 {
		args = append(args, "-ss", msec(trim.StartMs))
	}
	if trim.EndMs > 0 {
		args = append(args, "-to", msec(trim.EndMs))
	}
	args = append(args, "-i", in)
	if cover != "" {
		args = append(args, "-i", cover, "-map", "0:a:0", "-map", "1:v:0", "-c:v", "copy", "-disposition:v:0", "attached_pic")
	} else {
		args = append(args, "-map", "0:a:0")
	}
	args = append(args, "-c:a", "aac", "-b:a", "256k", "-map_metadata", "-1",
		"-metadata", "title="+tags.Title, "-metadata", "artist="+tags.Artist, "-metadata", "album="+tags.Album, "-metadata", "genre="+tags.Genre,
		"-movflags", "+faststart", "-f", "mp4", out)
	cmd := exec.CommandContext(ctx, t.FFmpeg, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ffmpeg encode: %w: %s", err, tail(stderr.String()))
	}
	return nil
}

// SquareCover converts an image (file or URL) to a square 600×600 JPEG
// (center crop, e.g. for 16:9 YouTube thumbnails).
func (t *Tool) SquareCover(ctx context.Context, in, out string) error {
	cmd := exec.CommandContext(ctx, t.FFmpeg, "-hide_banner", "-nostats", "-y", "-i", in, "-frames:v", "1",
		"-vf", "crop='min(iw,ih)':'min(iw,ih)',scale=600:600", "-q:v", "3", out)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ffmpeg cover: %w: %s", err, tail(stderr.String()))
	}
	return nil
}

// ExtractCover writes the attached picture of an audio file as square JPEG.
func (t *Tool) ExtractCover(ctx context.Context, in, out string) error {
	cmd := exec.CommandContext(ctx, t.FFmpeg, "-hide_banner", "-nostats", "-y", "-i", in, "-an", "-map", "0:v:0",
		"-frames:v", "1", "-vf", "crop='min(iw,ih)':'min(iw,ih)',scale=600:600", "-q:v", "3", out)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ffmpeg extract cover: %w: %s", err, tail(stderr.String()))
	}
	return nil
}

func msec(ms int) string { return strconv.FormatFloat(float64(ms)/1000, 'f', 3, 64) }

func tail(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 400 {
		return s[len(s)-400:]
	}
	return s
}

func exitErr(err error) error {
	if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
		return fmt.Errorf("%w: %s", err, tail(string(ee.Stderr)))
	}
	return err
}
