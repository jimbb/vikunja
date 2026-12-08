// Vikunja is a to-do list application to facilitate your life.
// Copyright 2018-present Vikunja and contributors. All rights reserved.
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program.  If not, see <https://www.gnu.org/licenses/>.

package microsofttodo

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"code.vikunja.io/api/pkg/config"
	"code.vikunja.io/api/pkg/models"
	"code.vikunja.io/api/pkg/modules/migration"

	"github.com/d4l3k/messagediff"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConverting(t *testing.T) {

	testtime := &dateTimeTimeZone{
		DateTime: "2020-12-18T03:00:00.4770000",
		TimeZone: "UTC",
	}

	testtimeTime, err := time.Parse(time.RFC3339Nano, "2020-12-18T03:00:00.4770000Z")
	require.NoError(t, err)

	microsoftTodoData := []*project{
		{
			DisplayName: "Project 1",
			Tasks: []*task{
				{
					Title:  "Task 1",
					Status: "notStarted",
					Body: &body{
						Content:     "This is a description",
						ContentType: "text",
					},
				},
				{
					Title:             "Task 2",
					Status:            "completed",
					CompletedDateTime: testtime,
				},
				{
					Title:      "Task 3",
					Status:     "notStarted",
					Importance: "low",
				},
				{
					Title:      "Task 4",
					Status:     "notStarted",
					Importance: "high",
				},
				{
					Title:            "Task 5",
					Status:           "notStarted",
					IsReminderOn:     true,
					ReminderDateTime: testtime,
				},
				{
					Title:       "Task 6",
					Status:      "notStarted",
					DueDateTime: testtime,
				},
				{
					Title:       "Task 7",
					Status:      "notStarted",
					DueDateTime: testtime,
					Recurrence: &recurrence{
						Pattern: &pattern{
							// Every week
							Type:     "weekly",
							Interval: 1,
						},
					},
				},
			},
		},
		{
			DisplayName: "Project 2",
			Tasks: []*task{
				{
					Title:  "Task 1",
					Status: "notStarted",
				},
				{
					Title:  "Task 2",
					Status: "notStarted",
				},
			},
		},
	}

	expectedHierachie := []*models.ProjectWithTasksAndBuckets{
		{
			Project: models.Project{
				Title: "Migrated from Microsoft Todo",
				ID:    1,
			},
		},
		{
			Project: models.Project{
				ID:              2,
				ParentProjectID: models.Ptr(int64(1)),
				Title:           "Project 1",
			},
			Tasks: []*models.TaskWithComments{
				{
					Task: models.Task{
						Title:       "Task 1",
						Description: "This is a description",
					},
				},
				{
					Task: models.Task{
						Title:  "Task 2",
						Done:   true,
						DoneAt: testtimeTime,
					},
				},
				{
					Task: models.Task{
						Title:    "Task 3",
						Priority: 1,
					},
				},
				{
					Task: models.Task{
						Title:    "Task 4",
						Priority: 3,
					},
				},
				{
					Task: models.Task{
						Title: "Task 5",
						Reminders: []*models.TaskReminder{
							{
								Reminder: testtimeTime,
							},
						},
					},
				},
				{
					Task: models.Task{
						Title:   "Task 6",
						DueDate: testtimeTime,
					},
				},
				{
					Task: models.Task{
						Title:       "Task 7",
						DueDate:     testtimeTime,
						RepeatAfter: 60 * 60 * 24 * 7, // The amount of seconds in a week
					},
				},
			},
		},
		{
			Project: models.Project{
				Title:           "Project 2",
				ID:              3,
				ParentProjectID: models.Ptr(int64(1)),
			},
			Tasks: []*models.TaskWithComments{
				{
					Task: models.Task{
						Title: "Task 1",
					},
				},
				{
					Task: models.Task{
						Title: "Task 2",
					},
				},
			},
		},
	}

	hierachie, err := convertMicrosoftTodoData(microsoftTodoData)
	require.NoError(t, err)
	assert.NotNil(t, hierachie)
	if diff, equal := messagediff.PrettyDiff(hierachie, expectedHierachie); !equal {
		t.Errorf("converted microsoft todo data = %v, want %v, diff: %v", hierachie, expectedHierachie, diff)
	}
}

func TestMakeAuthenticatedGetRequestUpstreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"code":"itemNotFound","innerError":{"code":"MailboxNotEnabledForRESTAPI"}}}`))
	}))
	t.Cleanup(srv.Close)

	prevPrefix := apiPrefix
	apiPrefix = srv.URL + "/"
	t.Cleanup(func() { apiPrefix = prevPrefix })

	err := makeAuthenticatedGetRequest("token", "lists/delta", &projectsResponse{})

	var upstreamErr *migration.ErrUpstreamRequestFailed
	require.ErrorAs(t, err, &upstreamErr)
	assert.Equal(t, http.StatusNotFound, upstreamErr.StatusCode)
	assert.Contains(t, upstreamErr.Body, "MailboxNotEnabledForRESTAPI")
}

func TestMakeAuthenticatedGetRequestTooLarge(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"value":[],"padding":"` + strings.Repeat("x", 2048) + `"}`))
	}))
	t.Cleanup(srv.Close)

	prevPrefix, prevMax := apiPrefix, migration.MaxResponseBytes
	apiPrefix = srv.URL + "/"
	migration.MaxResponseBytes = 1024
	t.Cleanup(func() { apiPrefix, migration.MaxResponseBytes = prevPrefix, prevMax })

	err := makeAuthenticatedGetRequest("token", "lists/delta", &projectsResponse{})
	require.ErrorIs(t, err, migration.ErrResponseTooLarge)
}

func TestGetMicrosoftTodoDataItemLimit(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/lists/delta" {
			_, _ = w.Write([]byte(`{"value":[{"id":"l1","displayName":"list"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"value":[{"id":"t","title":"task"}],"@odata.nextLink":"` + srv.URL + `/lists/l1/tasks"}`))
	}))
	t.Cleanup(srv.Close)

	prevPrefix := apiPrefix
	apiPrefix = srv.URL + "/"
	config.MigrationMaxItems.Set(5)
	t.Cleanup(func() {
		apiPrefix = prevPrefix
		config.MigrationMaxItems.Set(100000)
	})

	_, err := getMicrosoftTodoData("token")
	var limitErr *migration.ErrImportItemLimitExceeded
	require.ErrorAs(t, err, &limitErr)
}

func TestGetMicrosoftTodoDataExpandsChecklistItems(t *testing.T) {
	var seenQueries []string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/lists/delta":
			_, _ = w.Write([]byte(`{"value":[{"id":"l1","displayName":"List 1"}]}`))
		case "/lists/l1/tasks":
			seenQueries = append(seenQueries, r.URL.RawQuery)
			if r.URL.Query().Get("page") == "" {
				_, _ = w.Write([]byte(`{"value":[{"id":"t1","title":"First","checklistItems":[{"id":"c1","displayName":"Step 1","isChecked":true,"createdDateTime":"2026-04-01T01:00:00Z"}]}],"@odata.nextLink":"` + srv.URL + `/lists/l1/tasks?$expand=checklistItems&page=2"}`))
				return
			}
			_, _ = w.Write([]byte(`{"value":[{"id":"t2","title":"Second"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	prevPrefix := apiPrefix
	apiPrefix = srv.URL + "/"
	t.Cleanup(func() { apiPrefix = prevPrefix })

	got, err := getMicrosoftTodoData("token")
	require.NoError(t, err)
	assert.Equal(t, []string{
		"$expand=checklistItems",
		"$expand=checklistItems&page=2",
	}, seenQueries)
	require.Len(t, got, 1)
	require.Len(t, got[0].Tasks, 2)
	require.Len(t, got[0].Tasks[0].ChecklistItems, 1)
	assert.Equal(t, "Step 1", got[0].Tasks[0].ChecklistItems[0].DisplayName)
	assert.True(t, got[0].Tasks[0].ChecklistItems[0].IsChecked)
}

func TestConvertChecklistItems(t *testing.T) {
	t1 := time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 4, 1, 11, 0, 0, 0, time.UTC)

	data := []*project{
		{
			DisplayName: "Project",
			Tasks: []*task{
				{
					Title:  "With body",
					Status: "notStarted",
					Body: &body{
						Content:     "Task notes",
						ContentType: "text",
					},
					ChecklistItems: []*checklistItem{
						{
							DisplayName:     "Second <step>",
							IsChecked:       false,
							CreatedDateTime: t2,
						},
						{
							DisplayName:     `First & "done"`,
							IsChecked:       true,
							CreatedDateTime: t1,
						},
					},
				},
				{
					Title:  "Without body",
					Status: "notStarted",
					ChecklistItems: []*checklistItem{
						{
							DisplayName:     "Only step",
							IsChecked:       false,
							CreatedDateTime: t1,
						},
					},
				},
			},
		},
	}

	got, err := convertMicrosoftTodoData(data)
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Len(t, got[1].Tasks, 2)

	expectedWithBody := "Task notes\n\n" +
		`<ul data-type="taskList">` +
		`<li data-checked="true" data-type="taskItem"><label><input type="checkbox" checked="checked"><span></span></label><div><p>First &amp; &#34;done&#34;</p></div></li>` +
		`<li data-checked="false" data-type="taskItem"><label><input type="checkbox"><span></span></label><div><p>Second &lt;step&gt;</p></div></li>` +
		`</ul>`
	assert.Equal(t, expectedWithBody, got[1].Tasks[0].Description)

	expectedWithoutBody := `<ul data-type="taskList">` +
		`<li data-checked="false" data-type="taskItem"><label><input type="checkbox"><span></span></label><div><p>Only step</p></div></li>` +
		`</ul>`
	assert.Equal(t, expectedWithoutBody, got[1].Tasks[1].Description)
}
