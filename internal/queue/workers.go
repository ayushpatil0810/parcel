package queue

import "fmt"

// MaxWorkerConcurrency bounds the slots allowed in one worker process.
const MaxWorkerConcurrency = 256

// ValidateWorkerQueues validates the bounded list shared by claims and liveness.
func ValidateWorkerQueues(queues []string) error {
	if len(queues) == 0 || len(queues) > 64 {
		return fmt.Errorf("%w: a worker must select between 1 and 64 queues", ErrInvalid)
	}
	for _, name := range queues {
		if !ValidName(name) {
			return fmt.Errorf("%w: invalid worker queue name", ErrInvalid)
		}
	}
	return nil
}
