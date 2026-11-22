package main

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSoftwareDeleteDuringBundleWrite(t *testing.T) {
	newSoftware := func(t *testing.T, name string, round int) string {
		t.Helper()

		return createResource(t, "/v1/software",
			fmt.Sprintf(`{"url": "https://example.org/bundle-delete-race/%s/%d", "publiccodeYml": "-"}`, name, round))
	}

	tests := []struct {
		name string
		// write sends the bundle write linking softwareID and returns its
		// status code.
		write func(t *testing.T, round int, softwareID string) func() int
	}{
		{
			name: "POST",
			write: func(_ *testing.T, round int, softwareID string) func() int {
				body := fmt.Sprintf(`{"name": "Bundle delete race %d", "softwareIds": [%q]}`, round, softwareID)

				return func() int { return sendAuthorized("POST", "/v1/bundles", body) }
			},
		},
		{
			name: "PATCH",
			write: func(t *testing.T, round int, softwareID string) func() int {
				t.Helper()

				other := newSoftware(t, "other", round)
				bundleID := createResource(t, "/v1/bundles",
					fmt.Sprintf(`{"name": "Bundle delete race %d", "softwareIds": [%q]}`, round, other))
				body := fmt.Sprintf(`{"softwareIds": [%q, %q]}`, other, softwareID)

				return func() int { return sendAuthorized("PATCH", "/v1/bundles/"+bundleID, body) }
			},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			loadFixtures(t)

			for round := range catalogDeleteRaceRounds {
				id := newSoftware(t, "deleted", round)
				write := test.write(t, round, id)

				start := make(chan struct{})
				written := make(chan int, 1)
				deleted := make(chan int, 1)

				go func() {
					<-start
					written <- write()
				}()

				go func() {
					<-start
					deleted <- sendAuthorized("DELETE", "/v1/software/"+id, "")
				}()

				close(start)

				writeCode, deleteCode := <-written, <-deleted

				assert.Contains(t, []int{200, 422}, writeCode, "round %d", round)
				assert.Equal(t, 204, deleteCode, "round %d", round)
				assert.Equal(t, 0, liveRows(t, "bundles_software", "software_id", id, false),
					"round %d: the bundle links the deleted software", round)
			}
		})
	}
}

func TestBundleWritesSharingSoftware(t *testing.T) {
	loadFixtures(t)

	for round := range catalogDeleteRaceRounds {
		first := createResource(t, "/v1/software",
			fmt.Sprintf(`{"url": "https://example.org/bundle-lock-order/first/%d", "publiccodeYml": "-"}`, round))
		second := createResource(t, "/v1/software",
			fmt.Sprintf(`{"url": "https://example.org/bundle-lock-order/second/%d", "publiccodeYml": "-"}`, round))

		start := make(chan struct{})
		codes := make(chan int, 2)

		// The same software in the opposite order: locked as listed, each
		// write would hold the row the other waits for.
		for i, ids := range [][2]string{{first, second}, {second, first}} {
			body := fmt.Sprintf(`{"name": "Bundle lock order %d %d", "softwareIds": [%q, %q]}`, round, i, ids[0], ids[1])

			go func() {
				<-start
				codes <- sendAuthorized("POST", "/v1/bundles", body)
			}()
		}

		close(start)

		assert.Equal(t, []int{200, 200}, []int{<-codes, <-codes}, "round %d", round)
	}
}
