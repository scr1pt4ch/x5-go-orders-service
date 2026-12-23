package order

import "fmt"

func CheckTransition(from, to Status) error {
	switch from {
	case StatusNew:
		if StatusProcessing == to || StatusCancelled == to {
			return nil
		}
	case StatusProcessing:
		if StatusCompleted == to || StatusCancelled == to {
			return nil
		}
	}

	return fmt.Errorf("%w: from %s to %s", ErrInvalidStatusTransition, from, to)
}

func IsKnownStatus(status Status) bool {
	switch status {
	case StatusNew, StatusProcessing, StatusCompleted, StatusCancelled:
		return true
	default:
		return false
	}
}
