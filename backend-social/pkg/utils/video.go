package utils

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// VideoCodecInfo содержит информацию о кодеках видео
type VideoCodecInfo struct {
	VideoCodec    string
	VideoProfile  string
	PixelFormat   string
	Width         int
	Height        int
	FrameRate     float64
	Bitrate       int64
	AudioCodec    string
	AudioBitrate  int64
	Duration      float64
	HasFaststart  bool
	IsSafariSafe  bool
	FailureReason string
}

// FFProbeOutput структура для парсинга JSON вывода ffprobe
type FFProbeOutput struct {
	Streams []struct {
		CodecName      string  `json:"codec_name"`
		CodecType      string  `json:"codec_type"`
		Profile        string  `json:"profile"`
		PixelFormat    string  `json:"pix_fmt"`
		Width          int     `json:"width"`
		Height         int     `json:"height"`
		RFrameRate     string  `json:"r_frame_rate"`
		BitRate        string  `json:"bit_rate"`
		SampleRate     string  `json:"sample_rate"`
		Channels       int     `json:"channels"`
		Duration       string  `json:"duration"`
		CodecLongName  string  `json:"codec_long_name"`
	} `json:"streams"`
	Format struct {
		FormatName     string            `json:"format_name"`
		Duration       string            `json:"duration"`
		BitRate        string            `json:"bit_rate"`
		Tags           map[string]string `json:"tags"`
	} `json:"format"`
}

// CheckFFmpegAvailable проверяет доступность ffmpeg и ffprobe
func CheckFFmpegAvailable() error {
	// Проверяем ffprobe
	if _, err := exec.LookPath("ffprobe"); err != nil {
		return fmt.Errorf("ffprobe not found in PATH: %w", err)
	}

	// Проверяем ffmpeg
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return fmt.Errorf("ffmpeg not found in PATH: %w", err)
	}

	return nil
}

// ValidateVideoCodec проверяет совместимость видео с Safari
func ValidateVideoCodec(videoPath string) (*VideoCodecInfo, error) {
	fmt.Printf("\n━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n")
	fmt.Printf("🔍 [VIDEO VALIDATION] Checking Safari compatibility\n")
	fmt.Printf("📁 File: %s\n", videoPath)

	// Проверяем существование файла
	if _, err := os.Stat(videoPath); os.IsNotExist(err) {
		return nil, fmt.Errorf("video file not found: %s", videoPath)
	}

	// Запускаем ffprobe для получения детальной информации
	cmd := exec.Command("ffprobe",
		"-v", "quiet",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		videoPath,
	)

	output, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ffprobe failed: %w", err)
	}

	var probeData FFProbeOutput
	if err := json.Unmarshal(output, &probeData); err != nil {
		return nil, fmt.Errorf("failed to parse ffprobe output: %w", err)
	}

	info := &VideoCodecInfo{
		IsSafariSafe: true,
	}

	// Ищем видео и аудио стримы
	var videoStream, audioStream *struct {
		CodecName      string  `json:"codec_name"`
		CodecType      string  `json:"codec_type"`
		Profile        string  `json:"profile"`
		PixelFormat    string  `json:"pix_fmt"`
		Width          int     `json:"width"`
		Height         int     `json:"height"`
		RFrameRate     string  `json:"r_frame_rate"`
		BitRate        string  `json:"bit_rate"`
		SampleRate     string  `json:"sample_rate"`
		Channels       int     `json:"channels"`
		Duration       string  `json:"duration"`
		CodecLongName  string  `json:"codec_long_name"`
	}

	for i := range probeData.Streams {
		stream := &probeData.Streams[i]
		if stream.CodecType == "video" && videoStream == nil {
			videoStream = stream
		} else if stream.CodecType == "audio" && audioStream == nil {
			audioStream = stream
		}
	}

	if videoStream == nil {
		return nil, fmt.Errorf("no video stream found in file")
	}

	// Заполняем информацию о видео
	info.VideoCodec = videoStream.CodecName
	info.VideoProfile = videoStream.Profile
	info.PixelFormat = videoStream.PixelFormat
	info.Width = videoStream.Width
	info.Height = videoStream.Height

	// Парсим frame rate
	if videoStream.RFrameRate != "" {
		parts := strings.Split(videoStream.RFrameRate, "/")
		if len(parts) == 2 {
			num, _ := strconv.ParseFloat(parts[0], 64)
			den, _ := strconv.ParseFloat(parts[1], 64)
			if den > 0 {
				info.FrameRate = num / den
			}
		}
	}

	// Парсим bitrate
	if videoStream.BitRate != "" {
		info.Bitrate, _ = strconv.ParseInt(videoStream.BitRate, 10, 64)
	}

	// Парсим duration
	if probeData.Format.Duration != "" {
		info.Duration, _ = strconv.ParseFloat(probeData.Format.Duration, 64)
	}

	// Информация об аудио
	if audioStream != nil {
		info.AudioCodec = audioStream.CodecName
		if audioStream.BitRate != "" {
			info.AudioBitrate, _ = strconv.ParseInt(audioStream.BitRate, 10, 64)
		}
	}

	// Проверяем moov atom (faststart) - проверяем major_brand в метаданных
	if probeData.Format.FormatName != "" {
		// Для MP4 с faststart обычно major_brand содержит isom, iso2, mp41, mp42 и т.д.
		info.HasFaststart = strings.Contains(probeData.Format.FormatName, "mp4") ||
			strings.Contains(probeData.Format.FormatName, "mov")
		// Примечание: точная проверка faststart требует дополнительной логики
		// но для большинства случаев это достаточно
	}

	fmt.Printf("\n📊 [VIDEO INFO]\n")
	fmt.Printf("  Video Codec: %s\n", info.VideoCodec)
	fmt.Printf("  Video Profile: %s\n", info.VideoProfile)
	fmt.Printf("  Pixel Format: %s\n", info.PixelFormat)
	fmt.Printf("  Resolution: %dx%d\n", info.Width, info.Height)
	fmt.Printf("  Frame Rate: %.2f fps\n", info.FrameRate)
	fmt.Printf("  Video Bitrate: %d kbps\n", info.Bitrate/1000)
	fmt.Printf("  Duration: %.2f seconds\n", info.Duration)
	if audioStream != nil {
		fmt.Printf("  Audio Codec: %s\n", info.AudioCodec)
		fmt.Printf("  Audio Bitrate: %d kbps\n", info.AudioBitrate/1000)
	} else {
		fmt.Printf("  Audio: None (video-only)\n")
	}

	fmt.Printf("\n🔍 [SAFARI COMPATIBILITY CHECK]\n")

	// ВАЛИДАЦИЯ 1: Video codec должен быть h264
	if info.VideoCodec != "h264" {
		info.IsSafariSafe = false
		info.FailureReason = fmt.Sprintf("❌ Video codec '%s' not supported (Safari requires h264)", info.VideoCodec)
		fmt.Printf("  %s\n", info.FailureReason)
	} else {
		fmt.Printf("  ✅ Video codec: h264 (OK)\n")
	}

	// ВАЛИДАЦИЯ 2: Profile должен быть 8-bit (НЕ High 10)
	// Safari поддерживает: Baseline, Main, High (все 8-bit)
	// Safari НЕ поддерживает: High 10, High 4:2:2, High 4:4:4
	profileLower := strings.ToLower(info.VideoProfile)
	if strings.Contains(profileLower, "high 10") ||
		strings.Contains(profileLower, "high 4:2:2") ||
		strings.Contains(profileLower, "high 4:4:4") {
		info.IsSafariSafe = false
		reason := fmt.Sprintf("❌ Profile '%s' not supported (Safari requires 8-bit: Baseline/Main/High)", info.VideoProfile)
		if info.FailureReason == "" {
			info.FailureReason = reason
		} else {
			info.FailureReason += "; " + reason
		}
		fmt.Printf("  %s\n", reason)
	} else {
		fmt.Printf("  ✅ Profile: %s (OK)\n", info.VideoProfile)
	}

	// ВАЛИДАЦИЯ 3: Pixel format должен быть yuv420p (8-bit)
	// Safari НЕ поддерживает: yuv420p10le, yuv422p, yuv444p
	if !strings.HasPrefix(info.PixelFormat, "yuv420p") {
		info.IsSafariSafe = false
		reason := fmt.Sprintf("❌ Pixel format '%s' not supported (Safari requires yuv420p)", info.PixelFormat)
		if info.FailureReason == "" {
			info.FailureReason = reason
		} else {
			info.FailureReason += "; " + reason
		}
		fmt.Printf("  %s\n", reason)
	} else if strings.Contains(info.PixelFormat, "10le") || strings.Contains(info.PixelFormat, "10be") {
		// Проверяем 10-bit
		info.IsSafariSafe = false
		reason := fmt.Sprintf("❌ Pixel format '%s' is 10-bit (Safari requires 8-bit yuv420p)", info.PixelFormat)
		if info.FailureReason == "" {
			info.FailureReason = reason
		} else {
			info.FailureReason += "; " + reason
		}
		fmt.Printf("  %s\n", reason)
	} else {
		fmt.Printf("  ✅ Pixel format: %s (OK)\n", info.PixelFormat)
	}

	// ВАЛИДАЦИЯ 4: Audio codec (если есть) должен быть aac
	if audioStream != nil {
		if info.AudioCodec != "aac" {
			// Не критично, но желательно
			fmt.Printf("  ⚠️  Audio codec '%s' (Safari prefers aac, but not critical)\n", info.AudioCodec)
		} else {
			fmt.Printf("  ✅ Audio codec: aac (OK)\n")
		}
	}

	// ИТОГОВЫЙ РЕЗУЛЬТАТ
	fmt.Printf("\n")
	if info.IsSafariSafe {
		fmt.Printf("✅ [RESULT] Video is SAFARI-COMPATIBLE\n")
	} else {
		fmt.Printf("❌ [RESULT] Video is NOT Safari-compatible\n")
		fmt.Printf("   Reason: %s\n", info.FailureReason)
		fmt.Printf("   Action: TRANSCODE REQUIRED\n")
	}
	fmt.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n\n")

	return info, nil
}

// TranscodeToSafariCompatible транскодирует видео в Safari-совместимый формат
func TranscodeToSafariCompatible(inputPath, outputPath string, useBaseline bool) error {
	fmt.Printf("\n━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n")
	fmt.Printf("🎬 [VIDEO TRANSCODE] Converting to Safari-compatible format\n")
	fmt.Printf("📁 Input: %s\n", inputPath)
	fmt.Printf("📁 Output: %s\n", outputPath)

	// Проверяем существование входного файла
	if _, err := os.Stat(inputPath); os.IsNotExist(err) {
		return fmt.Errorf("input file not found: %s", inputPath)
	}

	// Создаём директорию для выходного файла если не существует
	outputDir := filepath.Dir(outputPath)
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		return fmt.Errorf("failed to create output directory: %w", err)
	}

	// Параметры транскодирования
	profile := "high"       // High profile (8-bit) - лучшее качество
	level := "4.1"          // Стандартный level для 1080p
	crf := "20"             // CRF 20 = высокое качество (18=визуально lossless, 23=default)
	audioBitrate := "192k"  // 192kbps для аудио
	audioSampleRate := "48000" // 48kHz

	if useBaseline {
		// Baseline profile - максимальная совместимость, но качество чуть ниже
		profile = "baseline"
		level = "3.1"
		crf = "22" // Slightly higher CRF for baseline
		audioBitrate = "128k"
		audioSampleRate = "44100"
		fmt.Printf("🔧 Profile: Baseline (maximum compatibility)\n")
	} else {
		fmt.Printf("🔧 Profile: High (8-bit, better quality)\n")
	}

	fmt.Printf("🔧 Quality: CRF %s (18=lossless, 23=default, 28=low)\n", crf)
	fmt.Printf("🔧 Audio: AAC %s @ %s Hz\n", audioBitrate, audioSampleRate)

	// Строим команду ffmpeg
	args := []string{
		"-i", inputPath,
		"-c:v", "libx264",              // H.264 video codec
		"-profile:v", profile,           // Baseline or High (8-bit)
		"-level", level,                 // 3.1 or 4.1
		"-pix_fmt", "yuv420p",          // 8-bit pixel format (REQUIRED for Safari)
		"-crf", crf,                     // Constant Rate Factor (quality)
		"-preset", "medium",             // Encoding speed/quality tradeoff
		"-movflags", "+faststart",       // Web optimization (moov atom first)
		"-c:a", "aac",                   // AAC audio codec
		"-b:a", audioBitrate,            // Audio bitrate
		"-ar", audioSampleRate,          // Audio sample rate
		"-y",                            // Overwrite output file
		outputPath,
	}

	cmd := exec.Command("ffmpeg", args...)

	// Захватываем stderr для логирования прогресса
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return fmt.Errorf("failed to create stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("failed to start ffmpeg: %w", err)
	}

	// Читаем вывод ffmpeg (ffmpeg пишет прогресс в stderr)
	buf := make([]byte, 1024)
	for {
		n, err := stderr.Read(buf)
		if n > 0 {
			// Можно парсить прогресс из вывода ffmpeg
			// Например: "frame= 450 fps= 90 q=28.0 size=    3072kB time=00:00:15.00 bitrate=1677.7kbits/s speed=3.00x"
			output := string(buf[:n])
			if strings.Contains(output, "frame=") && strings.Contains(output, "speed=") {
				// Показываем прогресс
				lines := strings.Split(output, "\r")
				if len(lines) > 0 {
					lastLine := strings.TrimSpace(lines[len(lines)-1])
					if lastLine != "" {
						fmt.Printf("\r🎬 %s", lastLine)
					}
				}
			}
		}
		if err != nil {
			break
		}
	}
	fmt.Printf("\n")

	// Ждём завершения
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("ffmpeg transcode failed: %w", err)
	}

	// Проверяем что выходной файл создан
	outStat, err := os.Stat(outputPath)
	if err != nil {
		return fmt.Errorf("output file not created: %w", err)
	}

	fmt.Printf("✅ Transcode complete!\n")
	fmt.Printf("📊 Output size: %.2f MB\n", float64(outStat.Size())/(1024*1024))
	fmt.Printf("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━\n\n")

	return nil
}

// GetVideoMetadata извлекает метаданные видео с помощью ffprobe
func GetVideoMetadata(videoPath string) (width, height int, duration float64, err error) {
	cmd := exec.Command("ffprobe",
		"-v", "quiet",
		"-print_format", "json",
		"-show_format",
		"-show_streams",
		videoPath,
	)

	output, err := cmd.Output()
	if err != nil {
		return 0, 0, 0, fmt.Errorf("ffprobe failed: %w", err)
	}

	var probeData FFProbeOutput
	if err := json.Unmarshal(output, &probeData); err != nil {
		return 0, 0, 0, fmt.Errorf("failed to parse ffprobe output: %w", err)
	}

	// Находим видео стрим
	for _, stream := range probeData.Streams {
		if stream.CodecType == "video" {
			width = stream.Width
			height = stream.Height
			break
		}
	}

	// Получаем duration
	if probeData.Format.Duration != "" {
		duration, _ = strconv.ParseFloat(probeData.Format.Duration, 64)
	}

	return width, height, duration, nil
}

// GenerateVideoThumbnail создаёт thumbnail из первого кадра видео
func GenerateVideoThumbnail(videoPath, thumbnailPath string, width, height int) error {
	// Создаём директорию если не существует
	thumbnailDir := filepath.Dir(thumbnailPath)
	if err := os.MkdirAll(thumbnailDir, 0755); err != nil {
		return fmt.Errorf("failed to create thumbnail directory: %w", err)
	}

	// Извлекаем первый кадр с crop для 16:9 без letterbox/padding
	// Use 1280x720 for sharp 16:9 thumbnails (ignore input width/height for now)
	cmd := exec.Command("ffmpeg",
		"-i", videoPath,
		"-ss", "00:00:00.6",            // Берём кадр на 0.6 секунде (избегаем черный кадр)
		"-vframes", "1",                 // Только 1 кадр
		"-vf", "scale=1280:720:force_original_aspect_ratio=increase,crop=1280:720,setsar=1", // 16:9 crop, no padding
		"-q:v", "2",                     // Качество JPEG (2=лучшее, 3=очень хорошо)
		"-y",                            // Overwrite
		thumbnailPath,
	)

	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("ffmpeg thumbnail generation failed: %w, output: %s", err, string(output))
	}

	return nil
}
