package builtInFunctions

import (
	"math/big"
	"sync"

	"github.com/DharitriCore/drt-go-chain-core/core"
	"github.com/DharitriCore/drt-go-chain-core/core/check"
	vmcommon "github.com/DharitriCore/drt-go-chain-vm-common"
)

type dcdtNFTBurn struct {
	baseAlwaysActiveHandler
	keyPrefix             []byte
	dcdtStorageHandler    vmcommon.DCDTNFTStorageHandler
	globalSettingsHandler vmcommon.ExtendedDCDTGlobalSettingsHandler
	rolesHandler          vmcommon.DCDTRoleHandler
	enableEpochsHandler   vmcommon.EnableEpochsHandler
	funcGasCost           uint64
	mutExecution          sync.RWMutex
}

// NewDCDTNFTBurnFunc returns the dcdt NFT burn built-in function component
func NewDCDTNFTBurnFunc(
	funcGasCost uint64,
	dcdtStorageHandler vmcommon.DCDTNFTStorageHandler,
	globalSettingsHandler vmcommon.ExtendedDCDTGlobalSettingsHandler,
	rolesHandler vmcommon.DCDTRoleHandler,
) (*dcdtNFTBurn, error) {
	if check.IfNil(dcdtStorageHandler) {
		return nil, ErrNilDCDTNFTStorageHandler
	}
	if check.IfNil(globalSettingsHandler) {
		return nil, ErrNilGlobalSettingsHandler
	}
	if check.IfNil(rolesHandler) {
		return nil, ErrNilRolesHandler
	}

	e := &dcdtNFTBurn{
		keyPrefix:             []byte(baseDCDTKeyPrefix),
		dcdtStorageHandler:    dcdtStorageHandler,
		globalSettingsHandler: globalSettingsHandler,
		rolesHandler:          rolesHandler,
		funcGasCost:           funcGasCost,
		mutExecution:          sync.RWMutex{},
	}

	return e, nil
}

// NewDCDTNFTBurnFuncWithEnableEpochs returns the dcdt NFT burn built-in function component with enable epochs handler
func NewDCDTNFTBurnFuncWithEnableEpochs(
	funcGasCost uint64,
	dcdtStorageHandler vmcommon.DCDTNFTStorageHandler,
	globalSettingsHandler vmcommon.ExtendedDCDTGlobalSettingsHandler,
	rolesHandler vmcommon.DCDTRoleHandler,
	enableEpochsHandler vmcommon.EnableEpochsHandler,
) (*dcdtNFTBurn, error) {
	if check.IfNil(enableEpochsHandler) {
		return nil, ErrNilEnableEpochsHandler
	}
	e, err := NewDCDTNFTBurnFunc(funcGasCost, dcdtStorageHandler, globalSettingsHandler, rolesHandler)
	if err != nil {
		return nil, err
	}
	e.enableEpochsHandler = enableEpochsHandler
	return e, nil
}

// SetNewGasConfig is called whenever gas cost is changed
func (e *dcdtNFTBurn) SetNewGasConfig(gasCost *vmcommon.GasCost) {
	if gasCost == nil {
		return
	}

	e.mutExecution.Lock()
	e.funcGasCost = gasCost.BuiltInCost.DCDTNFTBurn
	e.mutExecution.Unlock()
}

// ProcessBuiltinFunction resolves DCDT NFT burn function call
// Requires 3 arguments:
// arg0 - token identifier
// arg1 - nonce
// arg2 - quantity to burn
func (e *dcdtNFTBurn) ProcessBuiltinFunction(
	acntSnd, _ vmcommon.UserAccountHandler,
	vmInput *vmcommon.ContractCallInput,
) (*vmcommon.VMOutput, error) {
	return e.processBuiltinFunction(acntSnd, nil, vmInput, nil)
}

func (e *dcdtNFTBurn) processBuiltinFunction(
	acntSnd, _ vmcommon.UserAccountHandler,
	vmInput *vmcommon.ContractCallInput,
	admission *dcdtSupplyAdmission,
) (*vmcommon.VMOutput, error) {
	e.mutExecution.RLock()
	defer e.mutExecution.RUnlock()

	err := checkDCDTNFTCreateBurnAddInput(acntSnd, vmInput, e.funcGasCost)
	if err != nil {
		return nil, err
	}
	if check.IfNil(acntSnd) {
		return nil, ErrNilUserAccount
	}
	if len(vmInput.Arguments) < 3 {
		return nil, ErrInvalidArguments
	}

	dcdtTokenKey := append(e.keyPrefix, vmInput.Arguments[0]...)
	err = e.isAllowedToBurn(acntSnd, vmInput.Arguments[0], admission != nil)
	if err != nil {
		return nil, err
	}

	nonce := big.NewInt(0).SetBytes(vmInput.Arguments[1]).Uint64()
	dcdtData, err := e.dcdtStorageHandler.GetDCDTNFTTokenOnSender(acntSnd, dcdtTokenKey, nonce)
	if err != nil {
		return nil, err
	}
	if nonce == 0 {
		return nil, ErrNFTDoesNotHaveMetadata
	}

	quantityToBurn := big.NewInt(0).SetBytes(vmInput.Arguments[2])
	fixLimits := !check.IfNil(e.enableEpochsHandler) && e.enableEpochsHandler.IsFlagEnabled(FixRawHooksCopyGasLimitsFlag)
	if dcdtData.Value.Cmp(quantityToBurn) < 0 || (fixLimits && quantityToBurn.Cmp(zero) <= 0) {
		return nil, ErrInvalidNFTQuantity
	}

	if err = admission.check(acntSnd, vmInput, nonce, 0, dcdtData.Type, quantityToBurn); err != nil {
		return nil, err
	}
	dcdtData.Value.Sub(dcdtData.Value, quantityToBurn)

	properties := vmcommon.NftSaveArgs{
		MustUpdateAllFields:         false,
		IsReturnWithError:           vmInput.ReturnCallAfterError,
		KeepMetaDataOnZeroLiquidity: false,
	}
	_, err = e.dcdtStorageHandler.SaveDCDTNFTToken(acntSnd.AddressBytes(), acntSnd, dcdtTokenKey, nonce, dcdtData, properties)
	if err != nil {
		return nil, err
	}

	keepMetaDataOnZeroLiquidity := fixLimits && (dcdtData.Type == uint32(core.DynamicSFT) || dcdtData.Type == uint32(core.DynamicMeta))
	err = e.dcdtStorageHandler.AddToLiquiditySystemAcc(dcdtTokenKey, dcdtData.Type, nonce, big.NewInt(0).Neg(quantityToBurn), keepMetaDataOnZeroLiquidity)
	if err != nil {
		return nil, err
	}

	vmOutput := &vmcommon.VMOutput{
		ReturnCode:   vmcommon.Ok,
		GasRemaining: vmInput.GasProvided - e.funcGasCost,
	}

	addDCDTEntryInVMOutput(vmOutput, []byte(core.BuiltInFunctionDCDTNFTBurn), vmInput.Arguments[0], nonce, quantityToBurn, vmInput.CallerAddr)

	return vmOutput, nil
}

func (e *dcdtNFTBurn) isAllowedToBurn(acntSnd vmcommon.UserAccountHandler, tokenID []byte, regulated bool) error {
	dcdtTokenKey := append(e.keyPrefix, tokenID...)
	isBurnForAll := e.globalSettingsHandler.IsBurnForAll(dcdtTokenKey)
	if isBurnForAll {
		if regulated {
			return ErrActionNotAllowed
		}
		return nil
	}

	return e.rolesHandler.CheckAllowedToExecute(acntSnd, tokenID, []byte(core.DCDTRoleNFTBurn))
}

// IsInterfaceNil returns true if underlying object in nil
func (e *dcdtNFTBurn) IsInterfaceNil() bool {
	return e == nil
}
