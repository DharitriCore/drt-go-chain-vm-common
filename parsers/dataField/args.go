package datafield

import (
	"github.com/DharitriCore/drt-go-chain-core/marshal"
)

// ArgsOperationDataFieldParser holds all the components required to create a new instance of data field parser
type ArgsOperationDataFieldParser struct {
	AddressLength                       int
	Marshalizer                         marshal.Marshalizer
	RelayedTransactionsV1V2DisableEpoch uint32
}
