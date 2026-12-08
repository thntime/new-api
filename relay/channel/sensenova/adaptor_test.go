package sensenova

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConvertImageRequestGenerations(t *testing.T) {
	gin.SetMode(gin.TestMode)

	body := `{"model":"sensenova-u1.5-lite","prompt":"a cat","n":1,"size":"2048x2048","response_format":"url","watermark":false,"output_format":"png","prompt_extend":false}`
	request := decodeImageRequest(t, body)
	c := newJSONContext(t, "/v1/images/generations", body)

	converted, err := (&Adaptor{}).ConvertImageRequest(c, &relaycommon.RelayInfo{
		RelayMode: relayconstant.RelayModeImagesGenerations,
	}, request)
	require.NoError(t, err)

	payload := payloadMap(t, converted)
	assert.Equal(t, "sensenova-u1.5-lite", payload["model"])
	assert.Equal(t, "a cat", payload["prompt"])
	assert.Equal(t, float64(1), payload["n"])
	assert.Equal(t, "2048x2048", payload["size"])
	assert.Equal(t, "url", payload["response_format"])
	assert.Equal(t, "png", payload["output_format"])
	assert.Equal(t, false, payload["watermark"])
	assert.Equal(t, false, payload["prompt_extend"])
	_, hasImages := payload["images"]
	assert.False(t, hasImages)
}

func TestConvertImageRequestEditsMultipart(t *testing.T) {
	gin.SetMode(gin.TestMode)

	body, contentType := multipartBody(t, map[string]string{
		"model":           "sensenova-u1.5-lite",
		"prompt":          "edit this image",
		"n":               "1",
		"response_format": "url",
		"output_format":   "jpeg",
		"prompt_extend":   "false",
	}, "image", "input.png", []byte("fake image"))
	c := newMultipartContext(t, "/v1/images/edits", body, contentType)
	require.NoError(t, c.Request.ParseMultipartForm(32<<20))

	request := dto.ImageRequest{
		Model:  "sensenova-u1.5-lite",
		Prompt: "edit this image",
		N:      common.GetPointer(uint(1)),
	}
	converted, err := (&Adaptor{}).ConvertImageRequest(c, &relaycommon.RelayInfo{
		RelayMode: relayconstant.RelayModeImagesEdits,
	}, request)
	require.NoError(t, err)

	var payload struct {
		Images         []imageRef `json:"images"`
		ResponseFormat string     `json:"response_format"`
		OutputFormat   string     `json:"output_format"`
		PromptExtend   *bool      `json:"prompt_extend"`
	}
	require.NoError(t, common.Unmarshal(marshalJSON(t, converted), &payload))

	require.Len(t, payload.Images, 1)
	const prefix = "data:image/png;base64,"
	require.True(t, strings.HasPrefix(payload.Images[0].ImageURL, prefix))
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(payload.Images[0].ImageURL, prefix))
	require.NoError(t, err)
	assert.Equal(t, []byte("fake image"), decoded)
	assert.Equal(t, "url", payload.ResponseFormat)
	assert.Equal(t, "jpeg", payload.OutputFormat)
	require.NotNil(t, payload.PromptExtend)
	assert.False(t, *payload.PromptExtend)
}

func TestConvertImageRequestEditsMultipartArrayFields(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	require.NoError(t, writer.WriteField("model", "sensenova-u1.5-lite"))
	require.NoError(t, writer.WriteField("prompt", "edit"))
	for field, name := range map[string]string{"image[]": "a.png", "image[0]": "b.jpg"} {
		part, err := writer.CreateFormFile(field, name)
		require.NoError(t, err)
		_, err = part.Write([]byte(name))
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	c := newMultipartContext(t, "/v1/images/edits", &body, writer.FormDataContentType())
	require.NoError(t, c.Request.ParseMultipartForm(32<<20))

	request := dto.ImageRequest{Model: "sensenova-u1.5-lite", Prompt: "edit"}
	converted, err := (&Adaptor{}).ConvertImageRequest(c, &relaycommon.RelayInfo{
		RelayMode: relayconstant.RelayModeImagesEdits,
	}, request)
	require.NoError(t, err)

	var payload struct {
		Images []imageRef `json:"images"`
	}
	require.NoError(t, common.Unmarshal(marshalJSON(t, converted), &payload))
	require.Len(t, payload.Images, 2)
	assert.True(t, strings.HasPrefix(payload.Images[0].ImageURL, "data:image/png;base64,"))
	assert.True(t, strings.HasPrefix(payload.Images[1].ImageURL, "data:image/jpeg;base64,"))
}

func TestConvertImageRequestEditsJSON(t *testing.T) {
	gin.SetMode(gin.TestMode)

	body := `{"model":"sensenova-u1.5-lite","prompt":"edit","images":[{"image_url":"https://example.com/a.png"},{"image_url":"https://example.com/b.png"}]}`
	request := decodeImageRequest(t, body)
	c := newJSONContext(t, "/v1/images/edits", body)

	converted, err := (&Adaptor{}).ConvertImageRequest(c, &relaycommon.RelayInfo{
		RelayMode: relayconstant.RelayModeImagesEdits,
	}, request)
	require.NoError(t, err)

	var payload struct {
		Images []imageRef `json:"images"`
	}
	require.NoError(t, common.Unmarshal(marshalJSON(t, converted), &payload))
	assert.Equal(t, []imageRef{
		{ImageURL: "https://example.com/a.png"},
		{ImageURL: "https://example.com/b.png"},
	}, payload.Images)
}

func TestConvertImageRequestRejectsUnsupported(t *testing.T) {
	gin.SetMode(gin.TestMode)

	sixImages := `[{"image_url":"https://example.com/1.png"},{"image_url":"https://example.com/2.png"},{"image_url":"https://example.com/3.png"},{"image_url":"https://example.com/4.png"},{"image_url":"https://example.com/5.png"},{"image_url":"https://example.com/6.png"}]`
	cases := []struct {
		name    string
		body    string
		request dto.ImageRequest
	}{
		{
			name:    "mask",
			body:    `{"model":"sensenova-u1.5-lite","prompt":"edit","images":[{"image_url":"https://example.com/a.png"}],"mask":"https://example.com/mask.png"}`,
			request: decodeImageRequest(t, `{"model":"sensenova-u1.5-lite","prompt":"edit","images":[{"image_url":"https://example.com/a.png"}],"mask":"https://example.com/mask.png"}`),
		},
		{
			name:    "stream",
			body:    `{"model":"sensenova-u1.5-lite","prompt":"edit","images":[{"image_url":"https://example.com/a.png"}],"stream":true}`,
			request: decodeImageRequest(t, `{"model":"sensenova-u1.5-lite","prompt":"edit","images":[{"image_url":"https://example.com/a.png"}],"stream":true}`),
		},
		{
			name:    "missing image",
			body:    `{"model":"sensenova-u1.5-lite","prompt":"edit"}`,
			request: decodeImageRequest(t, `{"model":"sensenova-u1.5-lite","prompt":"edit"}`),
		},
		{
			name:    "too many images",
			body:    `{"model":"sensenova-u1.5-lite","prompt":"edit","images":` + sixImages + `}`,
			request: decodeImageRequest(t, `{"model":"sensenova-u1.5-lite","prompt":"edit","images":`+sixImages+`}`),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newJSONContext(t, "/v1/images/edits", tc.body)
			_, err := (&Adaptor{}).ConvertImageRequest(c, &relaycommon.RelayInfo{
				RelayMode: relayconstant.RelayModeImagesEdits,
			}, tc.request)
			require.Error(t, err)

			var apiErr *types.NewAPIError
			require.ErrorAs(t, err, &apiErr)
			assert.Equal(t, http.StatusBadRequest, apiErr.StatusCode)
			assert.True(t, types.IsSkipRetryError(apiErr))
		})
	}
}

func TestDoRequestSendsJSONForMultipartEdit(t *testing.T) {
	gin.SetMode(gin.TestMode)

	var (
		gotContentType string
		gotAuth        string
		gotPath        string
		gotBody        []byte
	)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotContentType = r.Header.Get("Content-Type")
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"created":1,"data":[{"url":"https://example.com/out.png"}]}`))
	}))
	defer upstream.Close()

	body, contentType := multipartBody(t, map[string]string{
		"model":  "sensenova-u1.5-lite",
		"prompt": "edit this image",
	}, "image", "input.png", []byte("fake image"))
	c := newMultipartContext(t, "/v1/images/edits", body, contentType)
	require.NoError(t, c.Request.ParseMultipartForm(32<<20))

	request := dto.ImageRequest{
		Model:  "sensenova-u1.5-lite",
		Prompt: "edit this image",
		N:      common.GetPointer(uint(1)),
	}
	info := &relaycommon.RelayInfo{
		RelayMode:      relayconstant.RelayModeImagesEdits,
		RequestURLPath: "/v1/images/edits",
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:    constant.ChannelTypeSenseNova,
			ChannelBaseUrl: upstream.URL,
			ApiKey:         "k",
		},
	}

	converted, err := (&Adaptor{}).ConvertImageRequest(c, info, request)
	require.NoError(t, err)
	convertedBody := marshalJSON(t, converted)

	// The client context still carries the multipart Content-Type; the adaptor
	// must send the converted JSON body with application/json.
	reqCtx, _ := gin.CreateTestContext(httptest.NewRecorder())
	reqCtx.Request = httptest.NewRequest(http.MethodPost, "/v1/images/edits", bytes.NewReader(convertedBody))
	reqCtx.Request.Header.Set("Content-Type", contentType)

	response, err := (&Adaptor{}).DoRequest(reqCtx, info, bytes.NewReader(convertedBody))
	require.NoError(t, err)
	httpResponse, ok := response.(*http.Response)
	require.True(t, ok)
	defer httpResponse.Body.Close()

	assert.Equal(t, "application/json", gotContentType)
	assert.Equal(t, "Bearer k", gotAuth)
	assert.Equal(t, "/v1/images/edits", gotPath)

	var payload struct {
		Images []imageRef `json:"images"`
	}
	require.NoError(t, common.Unmarshal(gotBody, &payload))
	require.Len(t, payload.Images, 1)
	assert.True(t, strings.HasPrefix(payload.Images[0].ImageURL, "data:image/png;base64,"))
}

func newJSONContext(t *testing.T, path, body string) *gin.Context {
	t.Helper()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	return c
}

func newMultipartContext(t *testing.T, path string, body *bytes.Buffer, contentType string) *gin.Context {
	t.Helper()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, path, body)
	c.Request.Header.Set("Content-Type", contentType)
	return c
}

func multipartBody(t *testing.T, fields map[string]string, fileField, filename string, data []byte) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range fields {
		require.NoError(t, writer.WriteField(key, value))
	}
	part, err := writer.CreateFormFile(fileField, filename)
	require.NoError(t, err)
	_, err = part.Write(data)
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	return &body, writer.FormDataContentType()
}

func decodeImageRequest(t *testing.T, body string) dto.ImageRequest {
	t.Helper()
	var request dto.ImageRequest
	require.NoError(t, common.Unmarshal([]byte(body), &request))
	return request
}

func payloadMap(t *testing.T, converted any) map[string]any {
	t.Helper()
	var payload map[string]any
	require.NoError(t, common.Unmarshal(marshalJSON(t, converted), &payload))
	return payload
}

func marshalJSON(t *testing.T, converted any) []byte {
	t.Helper()
	raw, err := common.Marshal(converted)
	require.NoError(t, err)
	return raw
}
