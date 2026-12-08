package sensenova

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/relay/channel/openai"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"

	"github.com/gin-gonic/gin"
)

// maxEditImages is the documented reference-image limit of the SenseNova
// image edit API.
const maxEditImages = 5

// Adaptor serves SenseNova channels. Text endpoints keep using the OpenAI
// adaptor; only the image endpoints are converted to SenseNova's JSON shape.
type Adaptor struct {
	openai.Adaptor
}

type imageRef struct {
	ImageURL string `json:"image_url"`
}

type imageRefInput struct {
	ImageURL string `json:"image_url"`
	URL      string `json:"url"`
}

func (r imageRefInput) value() string {
	if r.ImageURL != "" {
		return r.ImageURL
	}
	return r.URL
}

type imagePayload struct {
	Model          string          `json:"model"`
	Prompt         string          `json:"prompt"`
	N              int             `json:"n"`
	Size           string          `json:"size,omitempty"`
	ResponseFormat string          `json:"response_format,omitempty"`
	OutputFormat   json.RawMessage `json:"output_format,omitempty"`
	Watermark      *bool           `json:"watermark,omitempty"`
	PromptExtend   *bool           `json:"prompt_extend,omitempty"`
	Images         []imageRef      `json:"images,omitempty"`
}

func (a *Adaptor) ConvertImageRequest(c *gin.Context, info *relaycommon.RelayInfo, request dto.ImageRequest) (any, error) {
	if request.Stream != nil && *request.Stream {
		return nil, badRequest("sensenova image API does not support stream")
	}

	form, err := multipartForm(c)
	if err != nil {
		return nil, badRequest(fmt.Sprintf("invalid multipart form: %v", err))
	}
	if hasJSONValue(request.Mask) || (form != nil && (len(form.File["mask"]) > 0 || firstFormValue(form, "mask") != "")) {
		return nil, badRequest("sensenova image edits do not support mask")
	}

	payload := imagePayload{
		Model:          request.Model,
		Prompt:         request.Prompt,
		N:              1,
		Size:           request.Size,
		ResponseFormat: request.ResponseFormat,
		Watermark:      request.Watermark,
	}
	if request.N != nil && *request.N > 0 {
		payload.N = int(*request.N)
	}
	if hasJSONValue(request.OutputFormat) {
		payload.OutputFormat = request.OutputFormat
	}
	applyMultipartFields(form, &payload)
	if payload.PromptExtend == nil {
		if raw, ok := request.Extra["prompt_extend"]; ok {
			var promptExtend bool
			if err := common.Unmarshal(raw, &promptExtend); err == nil {
				payload.PromptExtend = &promptExtend
			}
		}
	}

	if info.RelayMode == relayconstant.RelayModeImagesEdits {
		images, err := editImages(request, form)
		if err != nil {
			return nil, err
		}
		payload.Images = images
	}
	return payload, nil
}

func (a *Adaptor) DoRequest(c *gin.Context, info *relaycommon.RelayInfo, requestBody io.Reader) (any, error) {
	if isImageMode(info.RelayMode) {
		// Converted image bodies are always JSON, even when the client sent
		// multipart, so they must not go through DoFormRequest.
		return channel.DoApiRequest(a, c, info, requestBody)
	}
	return a.Adaptor.DoRequest(c, info, requestBody)
}

func (a *Adaptor) SetupRequestHeader(c *gin.Context, header *http.Header, info *relaycommon.RelayInfo) error {
	if isImageMode(info.RelayMode) {
		channel.SetupApiRequestHeader(info, c, header)
		header.Set("Content-Type", "application/json")
		header.Set("Authorization", "Bearer "+info.ApiKey)
		return nil
	}
	return a.Adaptor.SetupRequestHeader(c, header, info)
}

func isImageMode(relayMode int) bool {
	return relayMode == relayconstant.RelayModeImagesGenerations ||
		relayMode == relayconstant.RelayModeImagesEdits
}

func editImages(request dto.ImageRequest, form *multipart.Form) ([]imageRef, error) {
	var (
		refs []imageRef
		err  error
	)
	switch {
	case hasJSONValue(request.Images):
		refs, err = decodeImageRefs(request.Images)
	case hasJSONValue(request.Image):
		refs, err = decodeImageRefs(request.Image)
	default:
		refs, err = multipartImageRefs(form)
	}
	if err != nil {
		return nil, badRequest(err.Error())
	}
	if len(refs) == 0 {
		return nil, badRequest("image is required for sensenova image edits")
	}
	if len(refs) > maxEditImages {
		return nil, badRequest(fmt.Sprintf("at most %d images are supported for sensenova image edits", maxEditImages))
	}
	return refs, nil
}

func decodeImageRefs(raw json.RawMessage) ([]imageRef, error) {
	var inputs []imageRefInput
	if err := common.Unmarshal(raw, &inputs); err == nil {
		refs := make([]imageRef, 0, len(inputs))
		for _, input := range inputs {
			if value := input.value(); value != "" {
				refs = append(refs, imageRef{ImageURL: value})
			}
		}
		if len(refs) > 0 {
			return refs, nil
		}
	}

	var urls []string
	if err := common.Unmarshal(raw, &urls); err == nil {
		refs := make([]imageRef, 0, len(urls))
		for _, url := range urls {
			if url != "" {
				refs = append(refs, imageRef{ImageURL: url})
			}
		}
		if len(refs) > 0 {
			return refs, nil
		}
	}

	var input imageRefInput
	if err := common.Unmarshal(raw, &input); err == nil {
		if value := input.value(); value != "" {
			return []imageRef{{ImageURL: value}}, nil
		}
	}

	var url string
	if err := common.Unmarshal(raw, &url); err == nil && url != "" {
		return []imageRef{{ImageURL: url}}, nil
	}
	return nil, errors.New("images must be a URL string or an object with image_url")
}

func multipartImageRefs(form *multipart.Form) ([]imageRef, error) {
	if form == nil {
		return nil, nil
	}
	var headers []*multipart.FileHeader
	headers = append(headers, form.File["image"]...)
	headers = append(headers, form.File["image[]"]...)

	arrayKeys := make([]string, 0)
	for key := range form.File {
		if key != "image" && key != "image[]" && strings.HasPrefix(key, "image[") {
			arrayKeys = append(arrayKeys, key)
		}
	}
	sort.Strings(arrayKeys)
	for _, key := range arrayKeys {
		headers = append(headers, form.File[key]...)
	}

	if len(headers) == 0 {
		if value := firstFormValue(form, "image"); value != "" {
			return []imageRef{{ImageURL: value}}, nil
		}
		return nil, nil
	}

	refs := make([]imageRef, 0, len(headers))
	for _, header := range headers {
		file, err := header.Open()
		if err != nil {
			return nil, fmt.Errorf("failed to open image file: %w", err)
		}
		data, err := io.ReadAll(file)
		_ = file.Close()
		if err != nil {
			return nil, fmt.Errorf("failed to read image file: %w", err)
		}
		mimeType := imageMimeType(header.Filename)
		refs = append(refs, imageRef{
			ImageURL: fmt.Sprintf("data:%s;base64,%s", mimeType, base64.StdEncoding.EncodeToString(data)),
		})
	}
	return refs, nil
}

func multipartForm(c *gin.Context) (*multipart.Form, error) {
	if c == nil || c.Request == nil {
		return nil, nil
	}
	if c.Request.MultipartForm != nil {
		return c.Request.MultipartForm, nil
	}
	if !strings.HasPrefix(c.Request.Header.Get("Content-Type"), "multipart/form-data") {
		return nil, nil
	}
	form, err := common.ParseMultipartFormReusable(c)
	if err != nil {
		return nil, err
	}
	c.Request.MultipartForm = form
	c.Request.PostForm = form.Value
	return form, nil
}

func applyMultipartFields(form *multipart.Form, payload *imagePayload) {
	if form == nil {
		return
	}
	if value := firstFormValue(form, "response_format"); value != "" {
		payload.ResponseFormat = value
	}
	if value := firstFormValue(form, "output_format"); value != "" {
		if raw, err := common.Marshal(value); err == nil {
			payload.OutputFormat = raw
		}
	}
	if value := firstFormValue(form, "prompt_extend"); value != "" {
		if promptExtend, err := strconv.ParseBool(value); err == nil {
			payload.PromptExtend = &promptExtend
		}
	}
}

func firstFormValue(form *multipart.Form, key string) string {
	if form == nil {
		return ""
	}
	values := form.Value[key]
	if len(values) == 0 {
		return ""
	}
	return strings.TrimSpace(values[0])
}

func hasJSONValue(raw json.RawMessage) bool {
	value := strings.TrimSpace(string(raw))
	return value != "" && value != "null"
}

func imageMimeType(filename string) string {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	default:
		return "image/png"
	}
}

func badRequest(message string) error {
	return types.NewErrorWithStatusCode(
		errors.New(message),
		types.ErrorCodeInvalidRequest,
		http.StatusBadRequest,
		types.ErrOptionWithSkipRetry(),
	)
}
