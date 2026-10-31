// Package events holds the in-process (frame events) handlers of the service.
package events

import (
	socialtraderv1 "buf.build/gen/go/stawi/socialtrader/protocolbuffers/go/socialtrader/v1"

	"github.com/stawilabs/socialtrader/apps/default/service/business"
)

// PoolIndexedEventName is the event the indexer emits for every pool event it
// writes; see business.PoolIndexedEventName.
const PoolIndexedEventName = business.PoolIndexedEventName

// PoolIndexedPayload is the payload type of PoolIndexedEventName.
type PoolIndexedPayload = socialtraderv1.PoolIndexed
