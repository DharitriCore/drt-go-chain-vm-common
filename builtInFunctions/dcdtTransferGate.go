package builtInFunctions

import (
	"bytes"
	"errors"
	"math/big"

	"github.com/DharitriCore/drt-go-chain-core/core"
	"github.com/DharitriCore/drt-go-chain-core/core/check"
	"github.com/DharitriCore/drt-go-chain-core/data/dcdt"
	vmcommon "github.com/DharitriCore/drt-go-chain-vm-common"
)

var (
	errInvalidDCDTTransferGate         = errors.New("invalid DCDT transfer gate or account resolver")
	errUncheckedDCDTTransfer           = errors.New("regulated DCDT transfer completed without admission")
	errUnavailableDCDTTransferMetadata = errors.New("DCDT transfer metadata unavailable")
)

// dcdtTransferAdmission is operation-local and never retained on a builtin.
// The native caller owns all account/dependency bindings and rollback.
type dcdtTransferAdmission struct {
	function string
	gate     vmcommon.DCDTTransferGate
	parsed   *vmcommon.ParsedDCDTTransfers
}

func (a *dcdtTransferAdmission) check(input *vmcommon.ContractCallInput, destination []byte, minimum int, transfers []*vmcommon.DCDTTransfer, source []byte) error {
	result := &vmcommon.ParsedDCDTTransfers{RcvAddr: destination, DCDTTransfers: transfers}
	if len(input.Arguments) > minimum {
		result.CallFunction = string(input.Arguments[minimum])
		result.CallArgs = input.Arguments[minimum+1:]
	}
	if err := a.gate.CheckTransfer(a.function, bytes.Clone(source), cloneParsedDCDTTransfers(result), cloneDCDTTransferInput(input)); err != nil {
		return err
	}
	a.parsed = cloneParsedDCDTTransfers(result)
	return nil
}

// singleTransferIdentifiers copies only the native identifier slot.
func singleTransferIdentifiers(input *vmcommon.ContractCallInput) ([][]byte, error) {
	if input == nil || len(input.Arguments) == 0 {
		return nil, nil
	}
	return [][]byte{bytes.Clone(input.Arguments[0])}, nil
}

func loadDCDTTransferMetadata(storage vmcommon.DCDTNFTStorageHandler, key []byte, nonce uint64, data *dcdt.DCDigitalToken, requireMetadata bool) error {
	metadata, err := storage.GetMetaDataFromSystemAccount(key, nonce)
	if requireMetadata {
		if err != nil {
			return err
		}
		if metadata == nil || metadata.Type == 0 {
			return errUnavailableDCDTTransferMetadata
		}
	}
	if metadata != nil && metadata.Type != 0 {
		data.Type = metadata.Type
		data.TokenMetaData = metadata.TokenMetaData
		data.Reserved = metadata.Reserved
	}
	return nil
}

func executeWithDCDTTransferGate(function string, input *vmcommon.ContractCallInput, resolve vmcommon.DCDTTransferAccountResolver, gate vmcommon.DCDTTransferGate,
	identify func(*vmcommon.ContractCallInput) ([][]byte, error),
	execute func(vmcommon.UserAccountHandler, vmcommon.UserAccountHandler, *vmcommon.ContractCallInput, *dcdtTransferAdmission) (*vmcommon.VMOutput, error),
) (*vmcommon.VMOutput, *vmcommon.ParsedDCDTTransfers, error) {
	if resolve == nil || check.IfNil(gate) {
		return nil, nil, errInvalidDCDTTransferGate
	}
	// Classification and native execution share this input. Callbacks see only detached views.
	working := cloneDCDTTransferInput(input)
	identifiers, err := identify(working)
	if err != nil {
		return nil, nil, err
	}
	regulated, err := gate.Classify(function, identifiers)
	if err != nil {
		return nil, nil, err
	}
	var admission *dcdtTransferAdmission
	if regulated {
		admission = &dcdtTransferAdmission{function: function, gate: gate}
	}
	sender, receiver, err := resolve(cloneDCDTTransferInput(working), regulated)
	if err != nil {
		return nil, nil, err
	}
	output, err := execute(sender, receiver, working, admission)
	if admission == nil {
		return output, nil, err
	}
	if err == nil && admission.parsed == nil {
		return nil, nil, errUncheckedDCDTTransfer
	}
	return output, cloneParsedDCDTTransfers(admission.parsed), err
}

// ProcessBuiltinFunctionWithDCDTTransferGate exposes this builtin's native parse.
func (e *dcdtTransfer) ProcessBuiltinFunctionWithDCDTTransferGate(input *vmcommon.ContractCallInput, resolve vmcommon.DCDTTransferAccountResolver, gate vmcommon.DCDTTransferGate) (*vmcommon.VMOutput, *vmcommon.ParsedDCDTTransfers, error) {
	return executeWithDCDTTransferGate(core.BuiltInFunctionDCDTTransfer, input, resolve, gate, singleTransferIdentifiers, e.processBuiltinFunction)
}

// ProcessBuiltinFunctionWithDCDTTransferGate exposes this builtin's native parse.
func (e *dcdtNFTTransfer) ProcessBuiltinFunctionWithDCDTTransferGate(input *vmcommon.ContractCallInput, resolve vmcommon.DCDTTransferAccountResolver, gate vmcommon.DCDTTransferGate) (*vmcommon.VMOutput, *vmcommon.ParsedDCDTTransfers, error) {
	return executeWithDCDTTransferGate(core.BuiltInFunctionDCDTNFTTransfer, input, resolve, gate, singleTransferIdentifiers, e.processBuiltinFunction)
}

// ProcessBuiltinFunctionWithDCDTTransferGate exposes the complete native vector.
func (e *dcdtNFTMultiTransfer) ProcessBuiltinFunctionWithDCDTTransferGate(input *vmcommon.ContractCallInput, resolve vmcommon.DCDTTransferAccountResolver, gate vmcommon.DCDTTransferGate) (*vmcommon.VMOutput, *vmcommon.ParsedDCDTTransfers, error) {
	// Use the same evaluated count policy for classification and native execution.
	var fixTransferCount bool
	identify := func(input *vmcommon.ContractCallInput) ([][]byte, error) {
		fixTransferCount = e.enableEpochsHandler.IsFlagEnabled(FixCorrectSmallIntAndGasLimitsFlag)
		return e.multiTransferIdentifiers(input, &fixTransferCount)
	}
	execute := func(sender, receiver vmcommon.UserAccountHandler, input *vmcommon.ContractCallInput, admission *dcdtTransferAdmission) (*vmcommon.VMOutput, error) {
		return e.processBuiltinFunction(sender, receiver, input, admission, &fixTransferCount)
	}
	return executeWithDCDTTransferGate(core.BuiltInFunctionMultiDCDTNFTTransfer, input, resolve, gate, identify, execute)
}

func cloneDCDTTransferInput(input *vmcommon.ContractCallInput) *vmcommon.ContractCallInput {
	if input == nil {
		return nil
	}
	result := *input
	result.CallerAddr, result.RecipientAddr = bytes.Clone(input.CallerAddr), bytes.Clone(input.RecipientAddr)
	result.Arguments = cloneDCDTTransferBytes(input.Arguments)
	if input.CallValue != nil {
		result.CallValue = new(big.Int).Set(input.CallValue)
	}
	result.OriginalTxHash, result.CurrentTxHash, result.PrevTxHash = bytes.Clone(input.OriginalTxHash), bytes.Clone(input.CurrentTxHash), bytes.Clone(input.PrevTxHash)
	result.TxGuardian, result.OriginalCallerAddr, result.RelayerAddr = bytes.Clone(input.TxGuardian), bytes.Clone(input.OriginalCallerAddr), bytes.Clone(input.RelayerAddr)
	if input.AsyncArguments != nil {
		async := *input.AsyncArguments
		async.CallID, async.CallerCallID, async.CallbackAsyncInitiatorCallID = bytes.Clone(async.CallID), bytes.Clone(async.CallerCallID), bytes.Clone(async.CallbackAsyncInitiatorCallID)
		result.AsyncArguments = &async
	}
	result.DCDTTransfers = cloneDCDTTransferList(input.DCDTTransfers)
	return &result
}

func cloneParsedDCDTTransfers(input *vmcommon.ParsedDCDTTransfers) *vmcommon.ParsedDCDTTransfers {
	if input == nil {
		return nil
	}
	return &vmcommon.ParsedDCDTTransfers{RcvAddr: bytes.Clone(input.RcvAddr), DCDTTransfers: cloneDCDTTransferList(input.DCDTTransfers), CallFunction: input.CallFunction, CallArgs: cloneDCDTTransferBytes(input.CallArgs)}
}

func cloneDCDTTransferList(input []*vmcommon.DCDTTransfer) []*vmcommon.DCDTTransfer {
	if input == nil {
		return nil
	}
	result := make([]*vmcommon.DCDTTransfer, len(input))
	for i, item := range input {
		if item == nil {
			continue
		}
		copy := *item
		copy.DCDTTokenName = bytes.Clone(item.DCDTTokenName)
		if item.DCDTValue != nil {
			copy.DCDTValue = new(big.Int).Set(item.DCDTValue)
		}
		result[i] = &copy
	}
	return result
}

func cloneDCDTTransferBytes(input [][]byte) [][]byte {
	if input == nil {
		return nil
	}
	result := make([][]byte, len(input))
	for i := range input {
		result[i] = bytes.Clone(input[i])
	}
	return result
}
