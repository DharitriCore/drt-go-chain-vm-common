package builtInFunctions

import (
	"bytes"
	"math"
	"math/big"

	"github.com/DharitriCore/drt-go-chain-core/core"
	"github.com/DharitriCore/drt-go-chain-core/core/check"
	vmcommon "github.com/DharitriCore/drt-go-chain-vm-common"
)

// dcdtSupplyAdmission lives only for this invocation. Native parse and native
// role/balance effects remain in the original builtin; this adds no journal.
type dcdtSupplyAdmission struct {
	function string
	gate     vmcommon.DRWASupplyGate
	checked  bool
}

func (a *dcdtSupplyAdmission) check(account vmcommon.UserAccountHandler, input *vmcommon.ContractCallInput,
	nonce, previousNonce uint64, tokenType uint32, quantity *big.Int) error {
	if a == nil {
		return nil
	}
	if check.IfNil(account) || input == nil || len(input.Arguments) == 0 || quantity == nil || quantity.Sign() <= 0 {
		return ErrInvalidArguments
	}
	if a.function == core.BuiltInFunctionDCDTNFTCreate && previousNonce == math.MaxUint64 {
		return ErrActionNotAllowed
	}
	effect := vmcommon.DRWASupplyEffect{TokenIdentifier: bytes.Clone(input.Arguments[0]),
		RoleAddress: bytes.Clone(account.AddressBytes()), TokenType: tokenType,
		Nonce: nonce, PreviousNonce: previousNonce, Quantity: new(big.Int).Set(quantity)}
	if err := a.gate.CheckSupply(a.function, effect, cloneDCDTTransferInput(input)); err != nil {
		return err
	}
	a.checked = true
	return nil
}

func executeWithDRWASupplyGate(function string, input *vmcommon.ContractCallInput,
	resolve vmcommon.DRWASupplyAccountResolver, gate vmcommon.DRWASupplyGate,
	execute func(vmcommon.UserAccountHandler, vmcommon.UserAccountHandler, *vmcommon.ContractCallInput, *dcdtSupplyAdmission) (*vmcommon.VMOutput, error),
) (*vmcommon.VMOutput, error) {
	if resolve == nil || check.IfNil(gate) {
		return nil, ErrActionNotAllowed
	}
	if input == nil {
		return nil, ErrNilVmInput
	}
	// Bind classification and execution to the same call before invoking callbacks.
	owned := cloneDCDTTransferInput(input)
	var identifier []byte
	if len(owned.Arguments) != 0 {
		identifier = bytes.Clone(owned.Arguments[0])
	}
	regulated, err := gate.ClassifySupply(function, identifier)
	if err != nil {
		return nil, err
	}
	var admission *dcdtSupplyAdmission
	if regulated {
		// The global/System-SC burn path is never a second regulated supply route.
		if function == core.BuiltInFunctionDCDTBurn || owned.Function != function {
			return nil, ErrActionNotAllowed
		}
		admission = &dcdtSupplyAdmission{function: function, gate: gate}
	}
	sender, receiver, err := resolve(cloneDCDTTransferInput(owned), regulated)
	if err != nil {
		return nil, err
	}
	output, err := execute(sender, receiver, owned, admission)
	if admission != nil {
		if err != nil {
			return nil, err
		}
		// The native caller owns rollback. Do not publish an unchecked result.
		if !admission.checked {
			return nil, ErrActionNotAllowed
		}
	}
	return output, err
}

func (e *dcdtLocalMint) ProcessBuiltinFunctionWithDRWASupplyGate(input *vmcommon.ContractCallInput, resolve vmcommon.DRWASupplyAccountResolver, gate vmcommon.DRWASupplyGate) (*vmcommon.VMOutput, error) {
	return executeWithDRWASupplyGate(core.BuiltInFunctionDCDTLocalMint, input, resolve, gate, e.processBuiltinFunction)
}
func (e *dcdtLocalBurn) ProcessBuiltinFunctionWithDRWASupplyGate(input *vmcommon.ContractCallInput, resolve vmcommon.DRWASupplyAccountResolver, gate vmcommon.DRWASupplyGate) (*vmcommon.VMOutput, error) {
	return executeWithDRWASupplyGate(core.BuiltInFunctionDCDTLocalBurn, input, resolve, gate, e.processBuiltinFunction)
}
func (e *dcdtNFTCreate) ProcessBuiltinFunctionWithDRWASupplyGate(input *vmcommon.ContractCallInput, resolve vmcommon.DRWASupplyAccountResolver, gate vmcommon.DRWASupplyGate) (*vmcommon.VMOutput, error) {
	return executeWithDRWASupplyGate(core.BuiltInFunctionDCDTNFTCreate, input, resolve, gate, e.processBuiltinFunction)
}
func (e *dcdtNFTAddQuantity) ProcessBuiltinFunctionWithDRWASupplyGate(input *vmcommon.ContractCallInput, resolve vmcommon.DRWASupplyAccountResolver, gate vmcommon.DRWASupplyGate) (*vmcommon.VMOutput, error) {
	return executeWithDRWASupplyGate(core.BuiltInFunctionDCDTNFTAddQuantity, input, resolve, gate, e.processBuiltinFunction)
}
func (e *dcdtNFTBurn) ProcessBuiltinFunctionWithDRWASupplyGate(input *vmcommon.ContractCallInput, resolve vmcommon.DRWASupplyAccountResolver, gate vmcommon.DRWASupplyGate) (*vmcommon.VMOutput, error) {
	return executeWithDRWASupplyGate(core.BuiltInFunctionDCDTNFTBurn, input, resolve, gate, e.processBuiltinFunction)
}
func (e *dcdtBurn) ProcessBuiltinFunctionWithDRWASupplyGate(input *vmcommon.ContractCallInput, resolve vmcommon.DRWASupplyAccountResolver, gate vmcommon.DRWASupplyGate) (*vmcommon.VMOutput, error) {
	return executeWithDRWASupplyGate(core.BuiltInFunctionDCDTBurn, input, resolve, gate,
		func(sender, receiver vmcommon.UserAccountHandler, in *vmcommon.ContractCallInput, _ *dcdtSupplyAdmission) (*vmcommon.VMOutput, error) {
			return e.ProcessBuiltinFunction(sender, receiver, in)
		})
}
