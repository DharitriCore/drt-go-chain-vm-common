package builtInFunctions

import (
	"bytes"
	"math"
	"math/big"
	"math/bits"
	"sync"

	"github.com/DharitriCore/drt-go-chain-core/core"
	"github.com/DharitriCore/drt-go-chain-core/core/check"
	"github.com/DharitriCore/drt-go-chain-core/data/dcdt"
	vmcommon "github.com/DharitriCore/drt-go-chain-vm-common"
)

const numArgsPerAdd = 3
const maxNoncesToDeletePerCall = 10000

type dcdtDeleteMetaData struct {
	baseActiveHandler
	allowedAddress      []byte
	delete              bool
	accounts            vmcommon.AccountsAdapter
	keyPrefix           []byte
	marshaller          vmcommon.Marshalizer
	enableEpochsHandler vmcommon.EnableEpochsHandler
	mutExecution        sync.RWMutex
	funcGasCost         uint64
	function            string
}

// ArgsNewDCDTDeleteMetadata defines the argument list for new dcdt delete metadata built in function
type ArgsNewDCDTDeleteMetadata struct {
	FuncGasCost         uint64
	Marshalizer         vmcommon.Marshalizer
	Accounts            vmcommon.AccountsAdapter
	AllowedAddress      []byte
	Delete              bool
	EnableEpochsHandler vmcommon.EnableEpochsHandler
}

// NewDCDTDeleteMetadataFunc returns the dcdt metadata deletion built-in function component
func NewDCDTDeleteMetadataFunc(
	args ArgsNewDCDTDeleteMetadata,
) (*dcdtDeleteMetaData, error) {
	if check.IfNil(args.Marshalizer) {
		return nil, ErrNilMarshalizer
	}
	if check.IfNil(args.Accounts) {
		return nil, ErrNilAccountsAdapter
	}
	if check.IfNil(args.EnableEpochsHandler) {
		return nil, ErrNilEnableEpochsHandler
	}

	e := &dcdtDeleteMetaData{
		keyPrefix:           []byte(baseDCDTKeyPrefix),
		marshaller:          args.Marshalizer,
		funcGasCost:         args.FuncGasCost,
		accounts:            args.Accounts,
		allowedAddress:      args.AllowedAddress,
		delete:              args.Delete,
		enableEpochsHandler: args.EnableEpochsHandler,
		function:            core.BuiltInFunctionMultiDCDTNFTTransfer,
	}

	e.baseActiveHandler.activeHandler = func() bool {
		return args.EnableEpochsHandler.IsFlagEnabled(SendAlwaysFlag)
	}

	return e, nil
}

// SetNewGasConfig is called whenever gas cost is changed
func (e *dcdtDeleteMetaData) SetNewGasConfig(gasCost *vmcommon.GasCost) {
	if gasCost == nil {
		return
	}
	e.mutExecution.Lock()
	e.funcGasCost = gasCost.BuiltInCost.DCDTNFTBurn
	e.mutExecution.Unlock()
}

// ProcessBuiltinFunction resolves DCDT delete and add metadata function call
func (e *dcdtDeleteMetaData) ProcessBuiltinFunction(
	_, _ vmcommon.UserAccountHandler,
	vmInput *vmcommon.ContractCallInput,
) (*vmcommon.VMOutput, error) {
	if vmInput == nil {
		return nil, ErrNilVmInput
	}
	if vmInput.CallValue == nil {
		return nil, ErrNilValue
	}
	if vmInput.CallValue.Cmp(zero) != 0 {
		return nil, ErrBuiltInFunctionCalledWithValue
	}
	if !bytes.Equal(vmInput.CallerAddr, e.allowedAddress) {
		return nil, ErrAddressIsNotAllowed
	}
	if !bytes.Equal(vmInput.CallerAddr, vmInput.RecipientAddr) {
		return nil, ErrInvalidRcvAddr
	}

	gasRemaining := uint64(0)
	if e.enableEpochsHandler.IsFlagEnabled(FixCorrectSmallIntAndGasLimitsFlag) {
		numOperations, err := e.countAndValidateOperations(vmInput.Arguments)
		if err != nil {
			return nil, err
		}
		e.mutExecution.RLock()
		funcGasCost := e.funcGasCost
		e.mutExecution.RUnlock()
		hi, gasToUse := bits.Mul64(numOperations, funcGasCost)
		if hi != 0 || vmInput.GasProvided < gasToUse {
			return nil, ErrNotEnoughGas
		}
		gasRemaining = vmInput.GasProvided - gasToUse
	}

	if e.delete {
		err := e.deleteMetadata(vmInput.Arguments)
		if err != nil {
			return nil, err
		}
	} else {
		err := e.addMetadata(vmInput.Arguments)
		if err != nil {
			return nil, err
		}
	}

	vmOutput := &vmcommon.VMOutput{
		ReturnCode:   vmcommon.Ok,
		GasRemaining: gasRemaining,
	}

	return vmOutput, nil
}

func (e *dcdtDeleteMetaData) countAndValidateOperations(args [][]byte) (uint64, error) {
	if !e.delete {
		if len(args)%numArgsPerAdd != 0 || len(args) < numArgsPerAdd {
			return 0, ErrInvalidNumOfArgs
		}
		return uint64(len(args) / numArgsPerAdd), nil
	}
	totalNonces := uint64(0)
	err := e.forEachDeleteTokenInterval(args, true, func(_ []byte, startIndex, endIndex uint64) error {
		count := endIndex - startIndex + 1
		if count > maxNoncesToDeletePerCall || totalNonces > maxNoncesToDeletePerCall-count {
			return ErrInvalidArguments
		}
		totalNonces += count
		return nil
	})
	if err != nil {
		return 0, err
	}
	if totalNonces == 0 {
		return 0, ErrInvalidNumOfArgs
	}
	return totalNonces, nil
}

// input is list(tokenID-numIntervals-list(start,end))
func (e *dcdtDeleteMetaData) deleteMetadata(args [][]byte) error {
	if len(args) < 4 {
		return ErrInvalidNumOfArgs
	}

	systemAcc, err := e.getSystemAccount()
	if err != nil {
		return err
	}

	strict := e.enableEpochsHandler.IsFlagEnabled(FixCorrectSmallIntAndGasLimitsFlag)
	err = e.forEachDeleteTokenInterval(args, strict, func(tokenID []byte, startIndex, endIndex uint64) error {
		return e.deleteMetadataForInterval(systemAcc, tokenID, startIndex, endIndex)
	})
	if err != nil {
		return err
	}

	return e.accounts.SaveAccount(systemAcc)
}

func (e *dcdtDeleteMetaData) forEachDeleteTokenInterval(
	args [][]byte,
	strict bool,
	fn func(tokenID []byte, startIndex, endIndex uint64) error,
) error {
	lenArgs := uint64(len(args))
	if lenArgs < 4 {
		return ErrInvalidNumOfArgs
	}
	for i := uint64(0); (strict && i < lenArgs) || (!strict && i+1 < lenArgs); {
		if i+1 >= lenArgs {
			return ErrInvalidNumOfArgs
		}
		tokenID := args[i]
		numIntervalsBig := big.NewInt(0).SetBytes(args[i+1])
		if strict && !numIntervalsBig.IsUint64() {
			return ErrInvalidNumOfArgs
		}
		numIntervals := numIntervalsBig.Uint64()
		i += 2
		if !vmcommon.ValidateToken(tokenID) {
			return ErrInvalidTokenID
		}
		if i >= lenArgs || numIntervals == 0 {
			return ErrInvalidNumOfArgs
		}
		if strict && numIntervals > (lenArgs-i)/2 {
			return ErrInvalidNumOfArgs
		}
		for k := uint64(0); k < numIntervals; k++ {
			if !strict && k > (lenArgs-i)/2 {
				return ErrInvalidNumOfArgs
			}
			j := i + k*2
			if j > lenArgs-2 {
				return ErrInvalidNumOfArgs
			}
			startBig := big.NewInt(0).SetBytes(args[j])
			endBig := big.NewInt(0).SetBytes(args[j+1])
			if strict && (!startBig.IsUint64() || !endBig.IsUint64()) {
				return ErrInvalidArguments
			}
			startIndex := startBig.Uint64()
			endIndex := endBig.Uint64()
			if endIndex < startIndex || endIndex == math.MaxUint64 {
				return ErrInvalidArguments
			}
			if startIndex == 0 {
				return ErrInvalidNonce
			}
			if err := fn(tokenID, startIndex, endIndex); err != nil {
				return err
			}
		}
		i += numIntervals * 2
	}
	return nil
}

func (e *dcdtDeleteMetaData) deleteMetadataForInterval(
	systemAcc vmcommon.UserAccountHandler,
	tokenID []byte,
	startIndex, endIndex uint64,
) error {
	dcdtTokenKey := append(e.keyPrefix, tokenID...)
	for nonce := startIndex; nonce <= endIndex; nonce++ {
		dcdtNFTTokenKey := computeDCDTNFTTokenKey(dcdtTokenKey, nonce)

		err := systemAcc.AccountDataHandler().SaveKeyValue(dcdtNFTTokenKey, nil)
		if err != nil {
			return err
		}

		if nonce == math.MaxUint64 {
			break
		}
	}

	return nil
}

// input is list(tokenID-nonce-metadata)
func (e *dcdtDeleteMetaData) addMetadata(args [][]byte) error {
	if len(args)%numArgsPerAdd != 0 || len(args) < numArgsPerAdd {
		return ErrInvalidNumOfArgs
	}

	systemAcc, err := e.getSystemAccount()
	if err != nil {
		return err
	}

	for i := 0; i < len(args); i += numArgsPerAdd {
		tokenID := args[i]
		nonce := big.NewInt(0).SetBytes(args[i+1]).Uint64()
		if nonce == 0 {
			return ErrInvalidNonce
		}

		if !vmcommon.ValidateToken(tokenID) {
			return ErrInvalidTokenID
		}

		dcdtTokenKey := append(e.keyPrefix, tokenID...)
		dcdtNFTTokenKey := computeDCDTNFTTokenKey(dcdtTokenKey, nonce)
		metaData := &dcdt.MetaData{}
		err = e.marshaller.Unmarshal(metaData, args[i+2])
		if err != nil {
			return err
		}
		if metaData.Nonce != nonce {
			return ErrInvalidMetadata
		}

		var tokenFromSystemSC *dcdt.DCDigitalToken
		tokenFromSystemSC, err = e.getDCDTDigitalTokenDataFromSystemAccount(systemAcc, dcdtNFTTokenKey)
		if err != nil {
			return err
		}

		if tokenFromSystemSC != nil && tokenFromSystemSC.TokenMetaData != nil {
			return ErrTokenHasValidMetadata
		}

		if tokenFromSystemSC == nil {
			tokenFromSystemSC = &dcdt.DCDigitalToken{
				Value: big.NewInt(0),
				Type:  uint32(core.NonFungible),
			}
		}
		tokenFromSystemSC.TokenMetaData = metaData
		err = e.marshalAndSaveData(systemAcc, tokenFromSystemSC, dcdtNFTTokenKey)
		if err != nil {
			return err
		}
	}

	err = e.accounts.SaveAccount(systemAcc)
	if err != nil {
		return err
	}

	return nil
}

func (e *dcdtDeleteMetaData) getDCDTDigitalTokenDataFromSystemAccount(
	systemAcc vmcommon.UserAccountHandler,
	dcdtNFTTokenKey []byte,
) (*dcdt.DCDigitalToken, error) {
	marshaledData, _, err := systemAcc.AccountDataHandler().RetrieveValue(dcdtNFTTokenKey)
	if core.IsGetNodeFromDBError(err) {
		return nil, err
	}
	if err != nil || len(marshaledData) == 0 {
		return nil, nil
	}

	dcdtData := &dcdt.DCDigitalToken{}
	err = e.marshaller.Unmarshal(dcdtData, marshaledData)
	if err != nil {
		return nil, err
	}

	return dcdtData, nil
}

func (e *dcdtDeleteMetaData) getSystemAccount() (vmcommon.UserAccountHandler, error) {
	systemSCAccount, err := e.accounts.LoadAccount(vmcommon.SystemAccountAddress)
	if err != nil {
		return nil, err
	}

	userAcc, ok := systemSCAccount.(vmcommon.UserAccountHandler)
	if !ok {
		return nil, ErrWrongTypeAssertion
	}

	return userAcc, nil
}

func (e *dcdtDeleteMetaData) marshalAndSaveData(
	systemAcc vmcommon.UserAccountHandler,
	dcdtData *dcdt.DCDigitalToken,
	dcdtNFTTokenKey []byte,
) error {
	marshaledData, err := e.marshaller.Marshal(dcdtData)
	if err != nil {
		return err
	}

	err = systemAcc.AccountDataHandler().SaveKeyValue(dcdtNFTTokenKey, marshaledData)
	if err != nil {
		return err
	}

	return nil
}

// IsInterfaceNil returns true if underlying object is nil
func (e *dcdtDeleteMetaData) IsInterfaceNil() bool {
	return e == nil
}
