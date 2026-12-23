package order

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTransitions(t *testing.T) {
	statuses := []Status{StatusNew, StatusProcessing, StatusCompleted, StatusCancelled}
	allowed := [][]bool{
		{false, true, false, true},
		{false, false, true, true},
		{false, false, false, false},
		{false, false, false, false},
	}

	for i, from := range statuses {
		for j, to := range statuses {
			t.Run(string(from)+" to "+string(to), func(t *testing.T) {
				err := CheckTransition(from, to)
				if allowed[i][j] {
					assert.NoError(t, err)
					return
				}
				assert.ErrorIs(t, err, ErrInvalidStatusTransition)
			})
		}
	}
}

func TestIsKnownStatus(t *testing.T) {
	for _, status := range []Status{StatusNew, StatusProcessing, StatusCompleted, StatusCancelled} {
		assert.True(t, IsKnownStatus(status), "status: %q", status)
	}

	assert.False(t, IsKnownStatus(""))
	assert.False(t, IsKnownStatus("unknown"))
}
