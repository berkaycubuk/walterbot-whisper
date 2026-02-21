package whisper

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"os"

	"walterbot/bot"
	"walterbot/provider"
	"walterbot/tools"
)

// WhisperModule implements bot.Module for Whisper speech-to-text integration.
type WhisperModule struct {
	bot.BaseModule
}

// New creates a new WhisperModule.
func New() *WhisperModule {
	return &WhisperModule{}
}

func (m *WhisperModule) Name() string { return "whisper" }

func (m *WhisperModule) Register(app *bot.App) {
	app.RegisterCliCmd("transcribe", bot.CliCommand{
		Help:    "Transcribe an audio file using the Whisper server",
		Handler: m.runTranscribe,
	})
}

// OnStartup registers the transcribe_audio tool so the agent can use it.
func (m *WhisperModule) OnStartup(app *bot.App) error {
	app.Registry.Register(tools.ToolDef{
		Spec: provider.Tool{
			Type: "function",
			Function: provider.ToolFunction{
				Name:        "transcribe_audio",
				Description: "Transcribe an audio file to text using the local Whisper server. Supports wav, mp3, ogg, flac, m4a, and other common audio formats.",
				Parameters: json.RawMessage(`{
					"type": "object",
					"properties": {
						"file_path": {
							"type": "string",
							"description": "Absolute path to the audio file to transcribe"
						},
						"language": {
							"type": "string",
							"description": "Language code (e.g. 'en', 'tr', 'de'). Leave empty for auto-detect."
						}
					},
					"required": ["file_path"]
				}`),
			},
		},
		Handler: func(args json.RawMessage) (string, error) {
			var params struct {
				FilePath string `json:"file_path"`
				Language string `json:"language"`
			}
			if err := json.Unmarshal(args, &params); err != nil {
				return "", fmt.Errorf("parse args: %w", err)
			}
			return transcribe(serverURL(), params.FilePath, params.Language)
		},
	})

	log.Printf("Whisper module ready (server: %s)", serverURL())
	return nil
}

func (m *WhisperModule) runTranscribe(app *bot.App, args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: transcribe <audio-file> [language]")
	}

	filePath := args[0]
	language := ""
	if len(args) > 1 {
		language = args[1]
	}

	result, err := transcribe(serverURL(), filePath, language)
	if err != nil {
		return err
	}

	fmt.Println(result)
	return nil
}

// serverURL returns the Whisper server URL from env or default.
func serverURL() string {
	if v := os.Getenv("WALTERBOT_WHISPER_URL"); v != "" {
		return v
	}
	return "http://localhost:8080"
}

// transcribe sends an audio file to the Whisper server and returns the text.
func transcribe(serverURL, filePath, language string) (string, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return "", fmt.Errorf("open audio file: %w", err)
	}
	defer f.Close()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	part, err := writer.CreateFormFile("file", filePath)
	if err != nil {
		return "", fmt.Errorf("create form file: %w", err)
	}
	if _, err := io.Copy(part, f); err != nil {
		return "", fmt.Errorf("copy file data: %w", err)
	}

	if language != "" {
		writer.WriteField("language", language)
	}
	writer.WriteField("response_format", "json")

	writer.Close()

	url := serverURL + "/inference"
	req, err := http.NewRequest("POST", url, &body)
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("whisper server request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("whisper server returned %d: %s", resp.StatusCode, string(respBody))
	}

	var result struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		// If JSON parsing fails, return raw response
		return string(respBody), nil
	}

	return result.Text, nil
}
