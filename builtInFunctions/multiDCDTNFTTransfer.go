package builtInFunctions

import (
	"bytes"
	"fmt"
	"math/big"
	"sync"

	"github.com/DharitriCore/drt-go-chain-core/core"
	"github.com/DharitriCore/drt-go-chain-core/core/check"
	"github.com/DharitriCore/drt-go-chain-core/data/dcdt"
	vmcommon "github.com/DharitriCore/drt-go-chain-vm-common"
)

type dcdtNFTMultiTransfer struct {
	baseActiveHandler
	*baseComponentsHolder
	keyPrefix      []byte
	payableHandler vmcommon.PayableChecker
	funcGasCost    uint64
	accounts       vmcommon.AccountsAdapter
	gasConfig      vmcommon.BaseOperationCost
	mutExecution   sync.RWMutex
	rolesHandler   vmcommon.DCDTRoleHandler
	baseTokenID    []byte
}

const argumentsPerTransfer = uint64(3)

// NewDCDTNFTMultiTransferFunc returns the dcdt NFT multi transfer built-in function component
func NewDCDTNFTMultiTransferFunc(
	funcGasCost uint64,
	marshaller vmcommon.Marshalizer,
	globalSettingsHandler vmcommon.GlobalMetadataHandler,
	accounts vmcommon.AccountsAdapter,
	shardCoordinator vmcommon.Coordinator,
	gasConfig vmcommon.BaseOperationCost,
	enableEpochsHandler vmcommon.EnableEpochsHandler,
	roleHandler vmcommon.DCDTRoleHandler,
	dcdtStorageHandler vmcommon.DCDTNFTStorageHandler,
) (*dcdtNFTMultiTransfer, error) {
	if check.IfNil(marshaller) {
		return nil, ErrNilMarshalizer
	}
	if check.IfNil(globalSettingsHandler) {
		return nil, ErrNilGlobalSettingsHandler
	}
	if check.IfNil(accounts) {
		return nil, ErrNilAccountsAdapter
	}
	if check.IfNil(shardCoordinator) {
		return nil, ErrNilShardCoordinator
	}
	if check.IfNil(enableEpochsHandler) {
		return nil, ErrNilEnableEpochsHandler
	}
	if check.IfNil(roleHandler) {
		return nil, ErrNilRolesHandler
	}
	if check.IfNil(dcdtStorageHandler) {
		return nil, ErrNilDCDTNFTStorageHandler
	}

	e := &dcdtNFTMultiTransfer{
		keyPrefix:      []byte(baseDCDTKeyPrefix),
		funcGasCost:    funcGasCost,
		accounts:       accounts,
		gasConfig:      gasConfig,
		mutExecution:   sync.RWMutex{},
		payableHandler: &disabledPayableHandler{},
		rolesHandler:   roleHandler,
		baseComponentsHolder: &baseComponentsHolder{
			dcdtStorageHandler:    dcdtStorageHandler,
			globalSettingsHandler: globalSettingsHandler,
			shardCoordinator:      shardCoordinator,
			enableEpochsHandler:   enableEpochsHandler,
			marshaller:            marshaller,
		},
		baseTokenID: []byte(vmcommon.REWAIdentifier),
	}

	e.baseActiveHandler.activeHandler = func() bool {
		return e.enableEpochsHandler.IsFlagEnabled(DCDTNFTImprovementV1Flag)
	}

	return e, nil
}

// SetPayableChecker will set the payableCheck handler to the function
func (e *dcdtNFTMultiTransfer) SetPayableChecker(payableHandler vmcommon.PayableChecker) error {
	if check.IfNil(payableHandler) {
		return ErrNilPayableHandler
	}

	e.payableHandler = payableHandler
	return nil
}

// SetNewGasConfig is called whenever gas cost is changed
func (e *dcdtNFTMultiTransfer) SetNewGasConfig(gasCost *vmcommon.GasCost) {
	if gasCost == nil {
		return
	}

	e.mutExecution.Lock()
	e.funcGasCost = gasCost.BuiltInCost.DCDTNFTMultiTransfer
	e.gasConfig = gasCost.BaseOperationCost
	e.mutExecution.Unlock()
}

// ProcessBuiltinFunction resolves DCDT NFT transfer roles function call
// Requires the following arguments:
// arg0 - destination address
// arg1 - number of tokens to transfer
// list of (tokenID - nonce - quantity) - in case of DCDT nonce == 0
// function and list of arguments for SC Call
// if cross-shard, the rest of arguments will be filled inside the SCR
// arg0 - number of tokens to transfer
// list of (tokenID - nonce - quantity/DCDT NFT data)
// function and list of arguments for SC Call
func (e *dcdtNFTMultiTransfer) ProcessBuiltinFunction(
	acntSnd, acntDst vmcommon.UserAccountHandler,
	vmInput *vmcommon.ContractCallInput,
) (*vmcommon.VMOutput, error) {
	return e.processBuiltinFunction(acntSnd, acntDst, vmInput, nil, nil)
}

// multiTransferArguments owns the native count and argument-prefix rules for both forms.
func (e *dcdtNFTMultiTransfer) multiTransferArguments(args [][]byte, first int, fixTransferCount *bool) (uint64, uint64, error) {
	var enforceRange bool
	if fixTransferCount == nil {
		enforceRange = e.enableEpochsHandler.IsFlagEnabled(FixCorrectSmallIntAndGasLimitsFlag)
	} else {
		enforceRange = *fixTransferCount
	}
	encodedCount := new(big.Int).SetBytes(args[first-1])
	count := encodedCount.Uint64()
	if enforceRange && (!encodedCount.IsUint64() || count > uint64(len(args))/argumentsPerTransfer) {
		return 0, 0, fmt.Errorf("%w, invalid number of transfers", ErrInvalidArguments)
	}
	if count == 0 {
		return 0, 0, fmt.Errorf("%w, 0 tokens to transfer", ErrInvalidArguments)
	}
	minimum := count*argumentsPerTransfer + uint64(first)
	if uint64(len(args)) < minimum {
		return 0, 0, fmt.Errorf("%w, invalid number of arguments", ErrInvalidArguments)
	}
	return count, minimum, nil
}

func (e *dcdtNFTMultiTransfer) multiTransferIdentifiers(input *vmcommon.ContractCallInput, fixTransferCount *bool) ([][]byte, error) {
	if input == nil || len(input.Arguments) < 4 {
		return nil, nil
	}
	first := 1
	if bytes.Equal(input.CallerAddr, input.RecipientAddr) {
		first = 2
	}
	count, _, err := e.multiTransferArguments(input.Arguments, first, fixTransferCount)
	if err != nil {
		// Execution still owns the native validation and its error ordering.
		return nil, nil
	}
	if boundsErr := checkMultiTransferIdentifierBounds(count, len(input.Arguments)-first); boundsErr != nil {
		// Preserve the earlier native checks that do not require resolved
		// accounts. An incomplete vector cannot be classified or resolved.
		if err = checkBasicDCDTArguments(input); err != nil {
			return nil, err
		}
		if first == 2 {
			if err = e.checkMultiTransferSenderDestination(input.CallerAddr, input.Arguments[0]); err != nil {
				return nil, err
			}
		} else if vmcommon.IsSystemAccountAddress(input.RecipientAddr) {
			return nil, ErrInvalidRcvAddr
		}
		return nil, boundsErr
	}

	identifiers := make([][]byte, int(count))
	for i := range identifiers {
		identifiers[i] = bytes.Clone(input.Arguments[first+i*int(argumentsPerTransfer)])
	}
	return identifiers, nil
}

// checkMultiTransferIdentifierBounds checks the available slots before the
// optional entry allocates or indexes the parsed count.
func checkMultiTransferIdentifierBounds(count uint64, availableArguments int) error {
	if count > uint64(availableArguments/int(argumentsPerTransfer)) {
		return fmt.Errorf("%w, invalid number of arguments", ErrInvalidArguments)
	}
	return nil
}

func (e *dcdtNFTMultiTransfer) processBuiltinFunction(
	acntSnd, acntDst vmcommon.UserAccountHandler,
	vmInput *vmcommon.ContractCallInput,
	admission *dcdtTransferAdmission,
	fixTransferCount *bool,
) (*vmcommon.VMOutput, error) {
	e.mutExecution.RLock()
	defer e.mutExecution.RUnlock()

	err := checkBasicDCDTArguments(vmInput)
	if err != nil {
		return nil, err
	}
	if len(vmInput.Arguments) < 4 {
		return nil, ErrInvalidArguments
	}

	if bytes.Equal(vmInput.CallerAddr, vmInput.RecipientAddr) {
		return e.processDCDTNFTMultiTransferOnSenderShard(acntSnd, vmInput, admission, fixTransferCount)
	}

	// in cross shard NFT transfer the sender account must be nil
	if !check.IfNil(acntSnd) {
		return nil, ErrInvalidRcvAddr
	}
	if check.IfNil(acntDst) || vmcommon.IsSystemAccountAddress(vmInput.RecipientAddr) {
		return nil, ErrInvalidRcvAddr
	}

	numOfTransfers, minNumOfArguments, shapeErr := e.multiTransferArguments(vmInput.Arguments, 1, fixTransferCount)
	if shapeErr != nil {
		return nil, shapeErr
	}

	vmOutput := &vmcommon.VMOutput{GasRemaining: vmInput.GasProvided}
	vmOutput.Logs = make([]*vmcommon.LogEntry, 0, numOfTransfers)
	startIndex := uint64(1)

	var prepared []*preparedDCDTReceiverLeg
	if admission != nil {
		prepared = make([]*preparedDCDTReceiverLeg, numOfTransfers)
		transfers := make([]*vmcommon.DCDTTransfer, numOfTransfers)
		for i := uint64(0); i < numOfTransfers; i++ {
			prepared[i], err = e.parseDCDTReceiverLeg(vmInput, startIndex+i*argumentsPerTransfer, true)
			if err != nil {
				return nil, err
			}
			transfers[i] = prepared[i].transfer
		}
		if err = admission.check(vmInput, vmInput.RecipientAddr, int(minNumOfArguments), transfers, vmInput.CallerAddr); err != nil {
			return nil, err
		}
	}
	err = e.payableHandler.CheckPayable(vmInput, vmInput.RecipientAddr, int(minNumOfArguments))
	if err != nil {
		return nil, err
	}

	topicTokenData := make([]*TopicTokenData, 0)
	for i := uint64(0); i < numOfTransfers; i++ {
		tokenStartIndex := startIndex + i*argumentsPerTransfer
		leg := (*preparedDCDTReceiverLeg)(nil)
		if prepared != nil {
			leg = prepared[i]
		} else {
			leg, err = e.parseDCDTReceiverLeg(vmInput, tokenStartIndex, false)
			if err != nil {
				return nil, err
			}
		}
		tokenID, nonce, value := leg.transfer.DCDTTokenName, leg.transfer.DCDTTokenNonce, leg.transfer.DCDTValue
		dcdtTokenKey := append(e.keyPrefix, tokenID...)
		if nonce > 0 {
			err = e.addNFTToDestination(vmInput.CallerAddr, vmInput.RecipientAddr, acntDst, leg.data, dcdtTokenKey, nonce, vmInput.ReturnCallAfterError)
		} else if bytes.Equal(e.baseTokenID, tokenID) {
			// The account may consume its input. Retain the native event amount.
			err = acntDst.AddToBalance(new(big.Int).Set(value))
		} else {
			err = addToDCDTBalance(acntDst, dcdtTokenKey, value, e.marshaller, e.globalSettingsHandler, vmInput.ReturnCallAfterError)
		}
		if err != nil {
			return nil, fmt.Errorf("%w for token %s", err, string(tokenID))
		}

		if e.enableEpochsHandler.IsFlagEnabled(ScToScLogEventFlag) {
			topicTokenData = append(topicTokenData,
				&TopicTokenData{
					tokenID,
					nonce,
					value,
				})
		} else {
			addDCDTEntryInVMOutput(vmOutput,
				[]byte(core.BuiltInFunctionMultiDCDTNFTTransfer),
				tokenID,
				nonce,
				value,
				vmInput.CallerAddr,
				acntDst.AddressBytes())
		}
	}

	if e.enableEpochsHandler.IsFlagEnabled(ScToScLogEventFlag) {
		addDCDTEntryForTransferInVMOutput(
			vmInput, vmOutput,
			[]byte(core.BuiltInFunctionMultiDCDTNFTTransfer),
			acntDst.AddressBytes(),
			topicTokenData,
		)
	}

	// no need to consume gas on destination - sender already paid for it
	var isSCCallAfter bool
	if e.enableEpochsHandler.IsFlagEnabled(FixCorrectSmallIntAndGasLimitsFlag) {
		isSCCallAfter = e.payableHandler.DetermineIsSCCallAfter(vmInput, vmInput.RecipientAddr, int(minNumOfArguments))
	} else {
		isSCCallAfter = len(vmInput.Arguments) > int(minNumOfArguments) && vmcommon.IsSmartContractAddress(vmInput.RecipientAddr)
	}
	if isSCCallAfter {
		var callArgs [][]byte
		if len(vmInput.Arguments) > int(minNumOfArguments)+1 {
			callArgs = vmInput.Arguments[minNumOfArguments+1:]
		}

		addOutputTransferToVMOutput(
			1,
			vmInput.CallerAddr,
			string(vmInput.Arguments[minNumOfArguments]),
			callArgs,
			vmInput.RecipientAddr,
			vmInput.GasLocked,
			vmInput.CallType,
			vmOutput)
	}

	return vmOutput, nil
}

func (e *dcdtNFTMultiTransfer) processDCDTNFTMultiTransferOnSenderShard(
	acntSnd vmcommon.UserAccountHandler,
	vmInput *vmcommon.ContractCallInput,
	admission *dcdtTransferAdmission,
	fixTransferCount *bool,
) (*vmcommon.VMOutput, error) {
	if check.IfNil(acntSnd) {
		return nil, ErrNilUserAccount
	}
	dstAddress := vmInput.Arguments[0]
	if err := e.checkMultiTransferSenderDestination(vmInput.CallerAddr, dstAddress); err != nil {
		return nil, err
	}
	numOfTransfers, minNumOfArguments, shapeErr := e.multiTransferArguments(vmInput.Arguments, 2, fixTransferCount)
	if shapeErr != nil {
		return nil, shapeErr
	}

	skipGasUse := noGasUseIfReturnCallAfterErrorWithFlag(e.enableEpochsHandler, vmInput)
	multiTransferCost := numOfTransfers * e.funcGasCost
	if vmInput.GasProvided < multiTransferCost && !skipGasUse {
		return nil, ErrNotEnoughGas
	}

	var prepared []*vmcommon.DCDTTransfer
	if admission != nil {
		if check.IfNil(acntSnd) {
			return nil, ErrNilUserAccount
		}
		prepared = make([]*vmcommon.DCDTTransfer, numOfTransfers)
		for i := uint64(0); i < numOfTransfers; i++ {
			var parseErr error
			prepared[i], parseErr = e.parseDCDTSenderLeg(vmInput, 2+i*argumentsPerTransfer,
				e.enableEpochsHandler.IsFlagEnabled(ConsistentTokensValuesLengthCheckFlag))
			if parseErr != nil {
				return nil, parseErr
			}
			leg := prepared[i]
			if bytes.Equal(leg.DCDTTokenName, e.baseTokenID) {
				if !e.enableEpochsHandler.IsFlagEnabled(REWAInDCDTMultiTransferFlag) {
					return nil, computeInsufficientQuantityDCDTError(leg.DCDTTokenName, leg.DCDTTokenNonce)
				}
				if leg.DCDTTokenNonce != 0 || leg.DCDTTokenType != uint32(core.Fungible) {
					return nil, ErrInvalidNonce
				}
			} else {
				// Resolve only immutable type here. Mutable balances must still
				// be read sequentially by the unchanged native effect helper.
				data, readErr := e.dcdtStorageHandler.GetDCDTNFTTokenOnSender(acntSnd, append(e.keyPrefix, leg.DCDTTokenName...), leg.DCDTTokenNonce)
				if readErr != nil {
					return nil, readErr
				}
				leg.DCDTTokenType = data.Type
			}
		}
		if err := admission.check(vmInput, dstAddress, int(minNumOfArguments), prepared, acntSnd.AddressBytes()); err != nil {
			return nil, err
		}
	}
	acntDst, err := e.loadAccountIfInShard(dstAddress)
	if err != nil {
		return nil, err
	}

	if !check.IfNil(acntDst) {
		err = e.payableHandler.CheckPayable(vmInput, dstAddress, int(minNumOfArguments))
		if err != nil {
			return nil, err
		}
	}

	vmOutput := &vmcommon.VMOutput{
		ReturnCode:   vmcommon.Ok,
		GasRemaining: computeGasRemainingIfNeeded(acntSnd, vmInput.GasProvided, multiTransferCost, skipGasUse),
		Logs:         make([]*vmcommon.LogEntry, 0, numOfTransfers),
	}

	startIndex := uint64(2)
	listDcdtData := make([]*dcdt.DCDigitalToken, numOfTransfers)
	listTransferData := make([]*vmcommon.DCDTTransfer, numOfTransfers)
	if prepared != nil {
		listTransferData = prepared
	}

	isConsistentTokensValuesLenghtCheckEnabled := e.enableEpochsHandler.IsFlagEnabled(ConsistentTokensValuesLengthCheckFlag)
	topicTokenData := make([]*TopicTokenData, 0)
	for i := uint64(0); i < numOfTransfers; i++ {
		tokenStartIndex := startIndex + i*argumentsPerTransfer
		if admission == nil {
			listTransferData[i], err = e.parseDCDTSenderLeg(vmInput, tokenStartIndex, isConsistentTokensValuesLenghtCheckEnabled)
			if err != nil {
				return nil, err
			}
		}

		listDcdtData[i], err = e.transferOneTokenOnSenderShard(
			acntSnd,
			acntDst,
			dstAddress,
			listTransferData[i],
			vmInput.ReturnCallAfterError)
		if core.IsGetNodeFromDBError(err) {
			return nil, err
		}
		if err != nil {
			return nil, fmt.Errorf("%w for token %s", err, string(listTransferData[i].DCDTTokenName))
		}

		if e.enableEpochsHandler.IsFlagEnabled(ScToScLogEventFlag) {
			topicTokenData = append(topicTokenData,
				&TopicTokenData{
					listTransferData[i].DCDTTokenName,
					listTransferData[i].DCDTTokenNonce,
					listTransferData[i].DCDTValue,
				})
		} else {
			addDCDTEntryInVMOutput(vmOutput,
				[]byte(core.BuiltInFunctionMultiDCDTNFTTransfer),
				listTransferData[i].DCDTTokenName,
				listTransferData[i].DCDTTokenNonce,
				listTransferData[i].DCDTValue,
				vmInput.CallerAddr,
				dstAddress)
		}
	}

	if e.enableEpochsHandler.IsFlagEnabled(ScToScLogEventFlag) {
		addDCDTEntryForTransferInVMOutput(
			vmInput, vmOutput,
			[]byte(core.BuiltInFunctionMultiDCDTNFTTransfer),
			dstAddress,
			topicTokenData,
		)
	}

	err = e.createDCDTNFTOutputTransfers(vmInput, vmOutput, listDcdtData, listTransferData, dstAddress, skipGasUse)
	if err != nil {
		return nil, err
	}

	if !check.IfNil(acntDst) {
		err = e.accounts.SaveAccount(acntDst)
		if err != nil {
			return nil, err
		}
	}

	return vmOutput, nil
}

func (e *dcdtNFTMultiTransfer) checkMultiTransferSenderDestination(caller, destination []byte) error {
	if len(destination) != len(caller) {
		return fmt.Errorf("%w, not a valid destination address", ErrInvalidArguments)
	}
	if bytes.Equal(destination, caller) {
		return fmt.Errorf("%w, can not transfer to self", ErrInvalidArguments)
	}
	if e.shardCoordinator.ComputeId(destination) == core.MetachainShardId || vmcommon.IsSystemAccountAddress(destination) {
		return ErrInvalidRcvAddr
	}
	return nil
}

func (e *dcdtNFTMultiTransfer) transferBaseToken(
	acntSnd vmcommon.UserAccountHandler,
	acntDst vmcommon.UserAccountHandler,
	transferData *vmcommon.DCDTTransfer,
) (*dcdt.DCDigitalToken, error) {
	if !e.enableEpochsHandler.IsFlagEnabled(REWAInDCDTMultiTransferFlag) {
		// do not enable this flag on SovereignShards - there is no need for that, as base token is already an DCDT
		return nil, computeInsufficientQuantityDCDTError(transferData.DCDTTokenName, transferData.DCDTTokenNonce)
	}

	if transferData.DCDTTokenNonce != 0 ||
		transferData.DCDTTokenType != uint32(core.Fungible) {
		return nil, ErrInvalidNonce
	}

	if !check.IfNil(acntSnd) {
		err := acntSnd.SubFromBalance(transferData.DCDTValue)
		if err != nil {
			return nil, err
		}
	}

	if !check.IfNil(acntDst) {
		err := acntDst.AddToBalance(transferData.DCDTValue)
		if err != nil {
			return nil, err
		}
	}

	baseDCDTData := &dcdt.DCDigitalToken{
		Type:  0,
		Value: big.NewInt(0).Set(transferData.DCDTValue),
	}
	return baseDCDTData, nil
}

func (e *dcdtNFTMultiTransfer) transferOneTokenOnSenderShard(
	acntSnd vmcommon.UserAccountHandler,
	acntDst vmcommon.UserAccountHandler,
	dstAddress []byte,
	transferData *vmcommon.DCDTTransfer,
	isReturnCallWithError bool,
) (*dcdt.DCDigitalToken, error) {
	if transferData.DCDTValue.Cmp(zero) <= 0 {
		return nil, ErrInvalidNFTQuantity
	}

	if bytes.Equal(transferData.DCDTTokenName, e.baseTokenID) {
		return e.transferBaseToken(acntSnd, acntDst, transferData)
	}

	if e.enableEpochsHandler.IsFlagEnabled(FixCorrectSmallIntAndGasLimitsFlag) && !vmcommon.ValidateToken(transferData.DCDTTokenName) {
		return nil, ErrInvalidTokenID
	}

	dcdtTokenKey := append(e.keyPrefix, transferData.DCDTTokenName...)
	dcdtData, err := e.dcdtStorageHandler.GetDCDTNFTTokenOnSender(acntSnd, dcdtTokenKey, transferData.DCDTTokenNonce)
	if err != nil {
		return nil, err
	}
	if e.enableEpochsHandler.IsFlagEnabled(FixCorrectSmallIntAndGasLimitsFlag) && transferData.DCDTTokenNonce > 0 && dcdtData.TokenMetaData == nil {
		return nil, ErrNFTDoesNotHaveMetadata
	}

	if dcdtData.Value.Cmp(transferData.DCDTValue) < 0 {
		return nil, computeInsufficientQuantityDCDTError(transferData.DCDTTokenName, transferData.DCDTTokenNonce)
	}
	dcdtData.Value.Sub(dcdtData.Value, transferData.DCDTValue)

	properties := vmcommon.NftSaveArgs{
		MustUpdateAllFields:         false,
		IsReturnWithError:           isReturnCallWithError,
		KeepMetaDataOnZeroLiquidity: false,
	}
	_, err = e.dcdtStorageHandler.SaveDCDTNFTToken(acntSnd.AddressBytes(), acntSnd, dcdtTokenKey, transferData.DCDTTokenNonce, dcdtData, properties)
	if err != nil {
		return nil, err
	}

	dcdtData.Value.Set(transferData.DCDTValue)

	tokenID := dcdtTokenKey
	if e.enableEpochsHandler.IsFlagEnabled(CheckCorrectTokenIDForTransferRoleFlag) {
		tokenID = transferData.DCDTTokenName
	}

	err = checkIfTransferCanHappenWithLimitedTransfer(tokenID, dcdtTokenKey, acntSnd.AddressBytes(), dstAddress, e.globalSettingsHandler, e.rolesHandler, acntSnd, acntDst, isReturnCallWithError)
	if err != nil {
		return nil, err
	}

	if !check.IfNil(acntDst) {
		err = e.addNFTToDestination(
			acntSnd.AddressBytes(),
			dstAddress,
			acntDst,
			dcdtData,
			dcdtTokenKey,
			transferData.DCDTTokenNonce,
			isReturnCallWithError,
		)
		if err != nil {
			return nil, err
		}
	} else {
		keepMetadataOnZeroLiquidity, err := shouldKeepMetaDataOnZeroLiquidity(acntSnd, transferData.DCDTTokenName, dcdtData.Type, e.marshaller, e.enableEpochsHandler)
		if err != nil {
			return nil, err
		}

		err = e.dcdtStorageHandler.AddToLiquiditySystemAcc(dcdtTokenKey, dcdtData.Type, transferData.DCDTTokenNonce, big.NewInt(0).Neg(transferData.DCDTValue), keepMetadataOnZeroLiquidity)
		if err != nil {
			return nil, err
		}
	}

	return dcdtData, nil
}

func computeInsufficientQuantityDCDTError(tokenID []byte, nonce uint64) error {
	err := fmt.Errorf("%w for token: %s", ErrInsufficientQuantityDCDT, string(tokenID))
	if nonce > 0 {
		err = fmt.Errorf("%w nonce %d", err, nonce)
	}

	return err
}

func (e *dcdtNFTMultiTransfer) loadAccountIfInShard(dstAddress []byte) (vmcommon.UserAccountHandler, error) {
	if e.shardCoordinator.SelfId() != e.shardCoordinator.ComputeId(dstAddress) {
		return nil, nil
	}

	accountHandler, errLoad := e.accounts.LoadAccount(dstAddress)
	if errLoad != nil {
		return nil, errLoad
	}
	userAccount, ok := accountHandler.(vmcommon.UserAccountHandler)
	if !ok {
		return nil, ErrWrongTypeAssertion
	}

	return userAccount, nil
}

func (e *dcdtNFTMultiTransfer) createDCDTNFTOutputTransfers(
	vmInput *vmcommon.ContractCallInput,
	vmOutput *vmcommon.VMOutput,
	listDCDTData []*dcdt.DCDigitalToken,
	listDCDTTransfers []*vmcommon.DCDTTransfer,
	dstAddress []byte,
	skipGasUse bool,
) error {
	multiTransferCallArgs := make([][]byte, 0, argumentsPerTransfer*uint64(len(listDCDTTransfers))+1)
	numTokenTransfer := big.NewInt(int64(len(listDCDTTransfers))).Bytes()
	multiTransferCallArgs = append(multiTransferCallArgs, numTokenTransfer)

	isCrossShard := e.shardCoordinator.SelfId() != e.shardCoordinator.ComputeId(dstAddress)
	fixLimits := e.enableEpochsHandler.IsFlagEnabled(FixRawHooksCopyGasLimitsFlag)
	priorMarshaledLen := uint64(0)
	for i, dcdtTransfer := range listDCDTTransfers {
		multiTransferCallArgs = append(multiTransferCallArgs, dcdtTransfer.DCDTTokenName)
		nonceAsBytes := []byte{0}
		if dcdtTransfer.DCDTTokenNonce > 0 {
			nonceAsBytes = big.NewInt(0).SetUint64(dcdtTransfer.DCDTTokenNonce).Bytes()
		}
		multiTransferCallArgs = append(multiTransferCallArgs, nonceAsBytes)

		if dcdtTransfer.DCDTTokenNonce > 0 {
			wasAlreadySent, err := e.dcdtStorageHandler.WasAlreadySentToDestinationShardAndUpdateState(dcdtTransfer.DCDTTokenName, dcdtTransfer.DCDTTokenNonce, dstAddress)
			if err != nil {
				return err
			}

			sendCrossShardAsMarshalledData := !wasAlreadySent || dcdtTransfer.DCDTValue.Cmp(oneValue) == 0 ||
				len(dcdtTransfer.DCDTValue.Bytes()) > vmcommon.MaxLengthForValueToOptTransfer
			if sendCrossShardAsMarshalledData {
				marshaledNFTTransfer, err := e.marshaller.Marshal(listDCDTData[i])
				if err != nil {
					return err
				}
				if isCrossShard && fixLimits &&
					len(marshaledNFTTransfer) <= vmcommon.MaxLengthForValueToOptTransfer {
					return ErrInvalidMetadata
				}

				if !skipGasUse {
					marshaledLen := uint64(len(marshaledNFTTransfer))
					gasForTransfer, ok := computeCrossShardNFTDataGas(
						marshaledLen,
						priorMarshaledLen,
						isCrossShard,
						fixLimits,
						e.gasConfig,
					)
					if !ok || gasForTransfer > vmOutput.GasRemaining {
						return ErrNotEnoughGas
					}
					vmOutput.GasRemaining -= gasForTransfer
					priorMarshaledLen += marshaledLen
				}

				multiTransferCallArgs = append(multiTransferCallArgs, marshaledNFTTransfer)
			} else {
				multiTransferCallArgs = append(multiTransferCallArgs, dcdtTransfer.DCDTValue.Bytes())
			}

		} else {
			multiTransferCallArgs = append(multiTransferCallArgs, dcdtTransfer.DCDTValue.Bytes())
		}
	}

	minNumOfArguments := uint64(len(listDCDTTransfers))*argumentsPerTransfer + 2
	if uint64(len(vmInput.Arguments)) > minNumOfArguments {
		multiTransferCallArgs = append(multiTransferCallArgs, vmInput.Arguments[minNumOfArguments:]...)
	}

	isSCCallAfter := e.payableHandler.DetermineIsSCCallAfter(vmInput, dstAddress, int(minNumOfArguments))

	if isCrossShard {
		gasToTransfer := uint64(0)
		if isSCCallAfter {
			gasToTransfer = vmOutput.GasRemaining
			vmOutput.GasRemaining = 0
		}
		addNFTTransferToVMOutput(
			1,
			dstAddress,
			core.BuiltInFunctionMultiDCDTNFTTransfer,
			multiTransferCallArgs,
			gasToTransfer,
			vmInput,
			vmOutput,
		)

		return nil
	}

	if isSCCallAfter {
		var callArgs [][]byte
		if uint64(len(vmInput.Arguments)) > minNumOfArguments+1 {
			callArgs = vmInput.Arguments[minNumOfArguments+1:]
		}

		addOutputTransferToVMOutput(
			1,
			vmInput.CallerAddr,
			string(vmInput.Arguments[minNumOfArguments]),
			callArgs,
			dstAddress,
			vmInput.GasLocked,
			vmInput.CallType,
			vmOutput)
	}

	return nil
}

// IsInterfaceNil returns true if underlying object in nil
func (e *dcdtNFTMultiTransfer) IsInterfaceNil() bool {
	return e == nil
}

// parseDCDTSenderLeg is the native sender tuple parse, shared by lazy ordinary
// execution and complete-vector gated preparation. It never reads a balance.
func (e *dcdtNFTMultiTransfer) parseDCDTSenderLeg(input *vmcommon.ContractCallInput, index uint64, checkLength bool) (*vmcommon.DCDTTransfer, error) {
	if len(input.Arguments[index+2]) > core.MaxLenForDCDTIssueMint && checkLength {
		return nil, fmt.Errorf("%w: max length for a transfer value is %d", ErrInvalidArguments, core.MaxLenForDCDTIssueMint)
	}
	transfer := &vmcommon.DCDTTransfer{
		DCDTValue:      big.NewInt(0).SetBytes(input.Arguments[index+2]),
		DCDTTokenName:  input.Arguments[index],
		DCDTTokenType:  0,
		DCDTTokenNonce: big.NewInt(0).SetBytes(input.Arguments[index+1]).Uint64(),
	}
	if transfer.DCDTTokenNonce > 0 {
		transfer.DCDTTokenType = uint32(core.NonFungible)
	}
	return transfer, nil
}

type preparedDCDTReceiverLeg struct {
	transfer *vmcommon.DCDTTransfer
	data     *dcdt.DCDigitalToken
}

// parseDCDTReceiverLeg owns the receiver's native full/compact metadata rules.
// Its effective quantity is the decoded Value, not a second numeric parser.
func (e *dcdtNFTMultiTransfer) parseDCDTReceiverLeg(input *vmcommon.ContractCallInput, index uint64, requireMetadata bool) (*preparedDCDTReceiverLeg, error) {
	tokenID := input.Arguments[index]
	if e.enableEpochsHandler.IsFlagEnabled(FixCorrectSmallIntAndGasLimitsFlag) && !bytes.Equal(e.baseTokenID, tokenID) && !vmcommon.ValidateToken(tokenID) {
		return nil, ErrInvalidTokenID
	}
	nonce := big.NewInt(0).SetBytes(input.Arguments[index+1]).Uint64()
	value := big.NewInt(0)
	var data *dcdt.DCDigitalToken
	if nonce > 0 {
		data = &dcdt.DCDigitalToken{Value: big.NewInt(0)}
		if len(input.Arguments[index+2]) > vmcommon.MaxLengthForValueToOptTransfer {
			if err := e.marshaller.Unmarshal(data, input.Arguments[index+2]); err != nil {
				return nil, fmt.Errorf("%w for token %s", err, string(tokenID))
			}
			if data.Value == nil {
				return nil, ErrNilValue
			}
		} else {
			data.Value = big.NewInt(0).SetBytes(input.Arguments[index+2])
			data.Type = uint32(core.NonFungible)
			if e.enableEpochsHandler.IsFlagEnabled(DynamicDcdtFlag) {
				err := loadDCDTTransferMetadata(e.dcdtStorageHandler, append(e.keyPrefix, tokenID...), nonce, data, requireMetadata)
				if err != nil {
					return nil, err
				}
			} else if requireMetadata {
				return nil, errUnavailableDCDTTransferMetadata
			}
		}
		value.Set(data.Value)
	} else {
		value.SetBytes(input.Arguments[index+2])
	}
	typ := uint32(core.Fungible)
	if data != nil {
		typ = data.Type
	}
	return &preparedDCDTReceiverLeg{transfer: &vmcommon.DCDTTransfer{DCDTTokenName: tokenID, DCDTTokenNonce: nonce, DCDTTokenType: typ, DCDTValue: value}, data: data}, nil
}
