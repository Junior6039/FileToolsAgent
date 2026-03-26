package converter

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// ProbeTimeout ffprobe 探测超时时间
const ProbeTimeout = 30 * time.Second

// VideoInfo 视频探测信息
type VideoInfo struct {
	Duration     float64 `json:"duration"`       // 时长 (秒)
	Width        int     `json:"width"`          // 视频宽度
	Height       int     `json:"height"`         // 视频高度
	VideoBitrate int64   `json:"video_bitrate"`  // 视频码率 (bps)
	AudioBitrate int64   `json:"audio_bitrate"`  // 音频码率 (bps)
	TotalBitrate int64   `json:"total_bitrate"`  // 总码率 (bps)
	FileSize     int64   `json:"file_size"`      // 文件大小 (bytes)
	Format       string  `json:"format"`         // 容器格式 (如 "mp4")
	VideoCodec   string  `json:"video_codec"`    // 视频编码 (如 "h264")
	AudioCodec   string  `json:"audio_codec"`    // 音频编码 (如 "aac")
}

// Resolution 返回 "宽x高" 格式的分辨率字符串
func (v *VideoInfo) Resolution() string {
	if v.Width > 0 && v.Height > 0 {
		return fmt.Sprintf("%dx%d", v.Width, v.Height)
	}
	return "unknown"
}

// DurationStr 返回可读的时长字符串，如 "5分12秒"
func (v *VideoInfo) DurationStr() string {
	d := time.Duration(v.Duration * float64(time.Second))
	minutes := int(d.Minutes())
	seconds := int(d.Seconds()) % 60
	if minutes > 0 {
		return fmt.Sprintf("%d分%d秒", minutes, seconds)
	}
	return fmt.Sprintf("%d秒", seconds)
}

// FileSizeMB 返回文件大小（MB）
func (v *VideoInfo) FileSizeMB() float64 {
	return float64(v.FileSize) / (1024 * 1024)
}

// AudioBitrateKbps 返回音频码率 (kbps)
func (v *VideoInfo) AudioBitrateKbps() int {
	return int(v.AudioBitrate / 1000)
}

// ffprobeResult ffprobe JSON 输出结构
type ffprobeResult struct {
	Format  ffprobeFormat   `json:"format"`
	Streams []ffprobeStream `json:"streams"`
}

type ffprobeFormat struct {
	Filename       string `json:"filename"`
	FormatName     string `json:"format_name"`
	FormatLongName string `json:"format_long_name"`
	Duration       string `json:"duration"`
	Size           string `json:"size"`
	BitRate        string `json:"bit_rate"`
}

type ffprobeStream struct {
	Index     int    `json:"index"`
	CodecType string `json:"codec_type"` // "video" / "audio"
	CodecName string `json:"codec_name"` // "h264" / "aac"
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	BitRate   string `json:"bit_rate"`
}

// ProbeVideo 使用 ffprobe 获取视频文件的详细信息
func ProbeVideo(ctx context.Context, ffmpegPath, inputPath string) (*VideoInfo, error) {
	// ffprobe 与 ffmpeg 同目录，替换命令名
	ffprobePath := deriveFfprobePath(ffmpegPath)

	// 设置超时
	probeCtx, cancel := context.WithTimeout(ctx, ProbeTimeout)
	defer cancel()

	args := []string{
		"-v", "quiet",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		inputPath,
	}

	cmd := exec.CommandContext(probeCtx, ffprobePath, args...)
	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ffprobe 执行失败: %w, 请确认已安装 FFmpeg", err)
	}

	var result ffprobeResult
	if err := json.Unmarshal(output, &result); err != nil {
		return nil, fmt.Errorf("解析 ffprobe 输出失败: %w", err)
	}

	return parseProbeResult(&result)
}

// parseProbeResult 将 ffprobe 输出解析为 VideoInfo
func parseProbeResult(result *ffprobeResult) (*VideoInfo, error) {
	info := &VideoInfo{}

	// 解析 format 信息
	if result.Format.Duration != "" {
		if d, err := strconv.ParseFloat(result.Format.Duration, 64); err == nil {
			info.Duration = d
		}
	}
	if result.Format.Size != "" {
		if s, err := strconv.ParseInt(result.Format.Size, 10, 64); err == nil {
			info.FileSize = s
		}
	}
	if result.Format.BitRate != "" {
		if b, err := strconv.ParseInt(result.Format.BitRate, 10, 64); err == nil {
			info.TotalBitrate = b
		}
	}
	info.Format = result.Format.FormatName

	// 解析 stream 信息
	for _, stream := range result.Streams {
		switch stream.CodecType {
		case "video":
			info.VideoCodec = stream.CodecName
			info.Width = stream.Width
			info.Height = stream.Height
			if stream.BitRate != "" {
				if b, err := strconv.ParseInt(stream.BitRate, 10, 64); err == nil {
					info.VideoBitrate = b
				}
			}
		case "audio":
			info.AudioCodec = stream.CodecName
			if stream.BitRate != "" {
				if b, err := strconv.ParseInt(stream.BitRate, 10, 64); err == nil {
					info.AudioBitrate = b
				}
			}
		}
	}

	// 如果没有解析到视频码率，通过总码率减去音频码率推算
	if info.VideoBitrate == 0 && info.TotalBitrate > 0 {
		info.VideoBitrate = info.TotalBitrate - info.AudioBitrate
	}

	// 如果没有音频码率信息，使用默认值 128kbps
	if info.AudioBitrate == 0 {
		info.AudioBitrate = 128000
	}

	if info.Duration <= 0 {
		return nil, fmt.Errorf("无法获取视频时长，文件可能不是有效的视频文件")
	}

	return info, nil
}

// deriveFfprobePath 根据 ffmpeg 路径推导 ffprobe 路径
func deriveFfprobePath(ffmpegPath string) string {
	if ffmpegPath == "" || ffmpegPath == "ffmpeg" {
		return "ffprobe"
	}
	// 如果是完整路径如 /usr/local/bin/ffmpeg，替换为 /usr/local/bin/ffprobe
	if strings.HasSuffix(ffmpegPath, "ffmpeg") {
		return strings.TrimSuffix(ffmpegPath, "ffmpeg") + "ffprobe"
	}
	return "ffprobe"
}
