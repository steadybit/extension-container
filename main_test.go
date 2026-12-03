// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 Steadybit GmbH

package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"unicode/utf8"

	"github.com/steadybit/action-kit/go/action_kit_api/v2"
	"github.com/steadybit/action-kit/go/action_kit_sdk"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The platform cuts parameter labels and descriptions after this many characters,
// so a longer tooltip ends mid-sentence in the UI.
const maxParameterTextLength = 255

func TestParameterTextsFitThePlatformLimit(t *testing.T) {
	registerActions(nil, nil)

	actions := action_kit_sdk.GetActionList().Actions
	require.NotEmpty(t, actions)
	for _, ref := range actions {
		rec := httptest.NewRecorder()
		http.DefaultServeMux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, ref.Path, nil))
		require.Equal(t, http.StatusOK, rec.Code, ref.Path)

		var desc action_kit_api.ActionDescription
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &desc), ref.Path)
		for _, p := range desc.Parameters {
			assert.LessOrEqual(t, utf8.RuneCountInString(p.Label), maxParameterTextLength, "label of %s.%s", desc.Id, p.Name)
			if p.Description != nil {
				assert.LessOrEqual(t, utf8.RuneCountInString(*p.Description), maxParameterTextLength, "description of %s.%s: %q", desc.Id, p.Name, *p.Description)
			}
		}
	}
}
