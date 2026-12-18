package builtInFunctions

import (
	"bytes"
	"errors"
	"math"
	"math/big"
	"sync"
	"testing"

	"github.com/DharitriCore/drt-go-chain-core/core"
	"github.com/DharitriCore/drt-go-chain-core/data/dcdt"
	"github.com/DharitriCore/drt-go-chain-core/data/vm"
	"github.com/DharitriCore/drt-go-chain-core/marshal"
	vmcommon "github.com/DharitriCore/drt-go-chain-vm-common"
	"github.com/DharitriCore/drt-go-chain-vm-common/mock"
	"github.com/stretchr/testify/require"
)

func enableFlagsForAdvisoryTests(extra ...core.EnableEpochFlag) *mock.EnableEpochsHandlerStub {
	set := map[core.EnableEpochFlag]bool{
		SaveToSystemAccountFlag:            true,
		SendAlwaysFlag:                     true,
		AlwaysSaveTokenMetaDataFlag:        true,
		DynamicDcdtFlag:                    true,
		DCDTNFTImprovementV1Flag:           true,
		SetGuardianFlag:                    true,
		CheckFunctionArgumentFlag:          true,
		CheckTransferFlag:                  true,
		FixOldTokenLiquidityFlag:           true,
		FixCorrectSmallIntAndGasLimitsFlag: true,
	}
	for _, f := range extra {
		set[f] = true
	}
	return &mock.EnableEpochsHandlerStub{
		IsFlagEnabledCalled: func(flag core.EnableEpochFlag) bool {
			return set[flag]
		},
	}
}

func TestAdvisory_VMC01_NilSenderAccountDoesNotPanic(t *testing.T) {
	t.Parallel()

	epochs := enableFlagsForAdvisoryTests()
	caller := bytes.Repeat([]byte{0x11}, 32)
	dest := bytes.Repeat([]byte{0x22}, 32)

	nftTransfer, err := NewDCDTNFTTransferFunc(
		10,
		&mock.MarshalizerMock{},
		&mock.GlobalSettingsHandlerStub{},
		&mock.AccountsStub{},
		&mock.ShardCoordinatorStub{},
		vmcommon.BaseOperationCost{},
		&mock.DCDTRoleHandlerStub{},
		createNewDCDTDataStorageHandler(),
		epochs,
	)
	require.NoError(t, err)

	vmInputNFT := &vmcommon.ContractCallInput{
		VMInput: vmcommon.VMInput{
			CallerAddr:  caller,
			CallValue:   big.NewInt(0),
			GasProvided: 100,
			Arguments:   [][]byte{[]byte("TOK-abcdef"), {1}, {1}, dest},
		},
		RecipientAddr: caller,
	}
	out, err := nftTransfer.ProcessBuiltinFunction(nil, nil, vmInputNFT)
	require.Nil(t, out)
	require.Equal(t, ErrNilUserAccount, err)

	multiTransfer, err := NewDCDTNFTMultiTransferFunc(
		10,
		&mock.MarshalizerMock{},
		&mock.GlobalSettingsHandlerStub{},
		&mock.AccountsStub{},
		&mock.ShardCoordinatorStub{},
		vmcommon.BaseOperationCost{},
		epochs,
		&mock.DCDTRoleHandlerStub{},
		createNewDCDTDataStorageHandler(),
	)
	require.NoError(t, err)

	vmInputMulti := &vmcommon.ContractCallInput{
		VMInput: vmcommon.VMInput{
			CallerAddr:  caller,
			CallValue:   big.NewInt(0),
			GasProvided: 100,
			Arguments:   [][]byte{dest, {1}, []byte("TOK-abcdef"), {1}, {1}},
		},
		RecipientAddr: caller,
	}
	out, err = multiTransfer.ProcessBuiltinFunction(nil, nil, vmInputMulti)
	require.Nil(t, out)
	require.Equal(t, ErrNilUserAccount, err)
}

func TestAdvisory_VMC02_VMC07_SetGuardianRaceAndEmptyServiceUID(t *testing.T) {
	t.Parallel()

	sender := bytes.Repeat([]byte{0x01}, 32)
	guardian := bytes.Repeat([]byte{0x02}, 32)

	t.Run("concurrent CheckIsExecutable and SetNewGasConfig is race-free", func(t *testing.T) {
		t.Parallel()

		args := createSetGuardianFuncMockArgs()
		sg, err := NewSetGuardianFunc(args)
		require.NoError(t, err)

		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			for i := uint64(1); i <= 200; i++ {
				sg.SetNewGasConfig(&vmcommon.GasCost{BuiltInCost: vmcommon.BuiltInCost{SetGuardian: i}})
			}
		}()
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				_ = sg.CheckIsExecutable(sender, big.NewInt(0), sender, 1000, [][]byte{guardian, []byte("uid")})
			}
		}()
		wg.Wait()
	})

	t.Run("empty serviceUID gated by FixRawHooksCopyGasLimitsFlag", func(t *testing.T) {
		t.Parallel()

		argsOff := createSetGuardianFuncMockArgs()
		argsOff.EnableEpochsHandler = enableFlagsForAdvisoryTests()
		sgOff, _ := NewSetGuardianFunc(argsOff)
		require.NoError(t, sgOff.CheckIsExecutable(sender, big.NewInt(0), sender, argsOff.FuncGasCost, [][]byte{guardian, {}}))

		argsOn := createSetGuardianFuncMockArgs()
		argsOn.EnableEpochsHandler = enableFlagsForAdvisoryTests(FixRawHooksCopyGasLimitsFlag)
		sgOn, _ := NewSetGuardianFunc(argsOn)
		err := sgOn.CheckIsExecutable(sender, big.NewInt(0), sender, argsOn.FuncGasCost, [][]byte{guardian, {}})
		require.ErrorIs(t, err, ErrInvalidServiceUID)
	})
}

func TestAdvisory_VMC03_DCDTDeleteMetadataBoundsAndGas(t *testing.T) {
	t.Parallel()

	sysAcc := mock.NewUserAccount(vmcommon.SystemAccountAddress)
	args := createMockArgsForNewDCDTDelete()
	args.FuncGasCost = 100
	args.Accounts = &mock.AccountsStub{
		LoadAccountCalled: func(_ []byte) (vmcommon.AccountHandler, error) {
			return sysAcc, nil
		},
	}
	args.EnableEpochsHandler = enableFlagsForAdvisoryTests(FixRawHooksCopyGasLimitsFlag)

	delFunc, err := NewDCDTDeleteMetadataFunc(args)
	require.NoError(t, err)

	delFunc.SetNewGasConfig(&vmcommon.GasCost{BuiltInCost: vmcommon.BuiltInCost{DCDTNFTBurn: 250}})

	// Exceeding maxNoncesToDeletePerCall fails in O(1) before touching trie
	vmInputHuge := &vmcommon.ContractCallInput{
		VMInput: vmcommon.VMInput{
			CallerAddr:  delFunc.allowedAddress,
			CallValue:   big.NewInt(0),
			GasProvided: 1_000_000_000,
			Arguments: [][]byte{
				[]byte("TOKEN-abcdef"),
				{1},
				{1},
				big.NewInt(maxNoncesToDeletePerCall + 2).Bytes(),
			},
		},
		RecipientAddr: delFunc.allowedAddress,
	}
	out, err := delFunc.ProcessBuiltinFunction(nil, nil, vmInputHuge)
	require.Nil(t, out)
	require.Equal(t, ErrInvalidArguments, err)

	// Valid 3-nonce delete requires 3 * 250 = 750 gas
	vmInputValid := &vmcommon.ContractCallInput{
		VMInput: vmcommon.VMInput{
			CallerAddr:  delFunc.allowedAddress,
			CallValue:   big.NewInt(0),
			GasProvided: 500,
			Arguments:   [][]byte{[]byte("TOKEN-abcdef"), {1}, {1}, {3}},
		},
		RecipientAddr: delFunc.allowedAddress,
	}
	out, err = delFunc.ProcessBuiltinFunction(nil, nil, vmInputValid)
	require.Nil(t, out)
	require.Equal(t, ErrNotEnoughGas, err)

	vmInputValid.GasProvided = 1000
	out, err = delFunc.ProcessBuiltinFunction(nil, nil, vmInputValid)
	require.NoError(t, err)
	require.Equal(t, uint64(250), out.GasRemaining)

	// Trailing odd argument is rejected under FixRawHooksCopyGasLimitsFlag
	vmInputTrailing := &vmcommon.ContractCallInput{
		VMInput: vmcommon.VMInput{
			CallerAddr:  delFunc.allowedAddress,
			CallValue:   big.NewInt(0),
			GasProvided: 1000,
			Arguments:   [][]byte{[]byte("TOKEN-abcdef"), {1}, {1}, {1}, []byte("trailing")},
		},
		RecipientAddr: delFunc.allowedAddress,
	}
	out, err = delFunc.ProcessBuiltinFunction(nil, nil, vmInputTrailing)
	require.Nil(t, out)
	require.Equal(t, ErrInvalidNumOfArgs, err)

	// Cumulative multi-interval > maxNoncesToDeletePerCall is rejected in O(1)
	vmInputMultiOver := &vmcommon.ContractCallInput{
		VMInput: vmcommon.VMInput{
			CallerAddr:  delFunc.allowedAddress,
			CallValue:   big.NewInt(0),
			GasProvided: 1_000_000_000,
			Arguments: [][]byte{
				[]byte("TOKEN-abcdef"),
				{2},
				{1}, big.NewInt(6000).Bytes(),
				big.NewInt(7000).Bytes(), big.NewInt(11001).Bytes(),
			},
		},
		RecipientAddr: delFunc.allowedAddress,
	}
	out, err = delFunc.ProcessBuiltinFunction(nil, nil, vmInputMultiOver)
	require.Nil(t, out)
	require.Equal(t, ErrInvalidArguments, err)

	// DCDTAddMetadata (delete=false) also charges dynamic gas under FixRawHooksCopyGasLimitsFlag
	argsAdd := createMockArgsForNewDCDTDelete()
	argsAdd.Delete = false
	argsAdd.Accounts = args.Accounts
	argsAdd.EnableEpochsHandler = args.EnableEpochsHandler
	addMetaFunc, err := NewDCDTDeleteMetadataFunc(argsAdd)
	require.NoError(t, err)
	addMetaFunc.SetNewGasConfig(&vmcommon.GasCost{BuiltInCost: vmcommon.BuiltInCost{DCDTNFTBurn: 250}})
	out, err = addMetaFunc.ProcessBuiltinFunction(nil, nil, &vmcommon.ContractCallInput{
		VMInput: vmcommon.VMInput{
			CallerAddr:  addMetaFunc.allowedAddress,
			CallValue:   big.NewInt(0),
			GasProvided: 400,
			Arguments: [][]byte{
				[]byte("TOKEN-abcdef"), {1}, []byte("meta1"),
				[]byte("TOKEN-abcdef"), {2}, []byte("meta2"),
			},
		},
		RecipientAddr: addMetaFunc.allowedAddress,
	})
	require.Nil(t, out)
	require.Equal(t, ErrNotEnoughGas, err)
}

func TestAdvisory_VMC04_NoCreatorlessFabricationOrShortMarshaledNFT(t *testing.T) {
	t.Parallel()

	caller := bytes.Repeat([]byte{0x11}, 32)
	acnt := mock.NewUserAccount(caller)
	globalSettings := &mock.GlobalSettingsHandlerStub{
		GetTokenTypeCalled: func(_ []byte) (uint32, error) {
			return uint32(core.DynamicSFT), nil
		},
	}
	storageMissing := &mock.DCDTNFTStorageHandlerStub{
		GetMetaDataFromSystemAccountCalled: func(_ []byte, _ uint64) (*dcdt.DCDigitalToken, error) {
			return nil, nil
		},
	}

	setURIs, err := NewDCDTSetNewURIsFunc(
		10,
		vmcommon.BaseOperationCost{StorePerByte: 1},
		&mock.AccountsStub{},
		globalSettings,
		storageMissing,
		&mock.DCDTRoleHandlerStub{},
		enableFlagsForAdvisoryTests(FixRawHooksCopyGasLimitsFlag),
		&mock.MarshalizerMock{},
	)
	require.NoError(t, err)

	vmInput := &vmcommon.ContractCallInput{
		VMInput: vmcommon.VMInput{
			CallerAddr:  caller,
			CallValue:   big.NewInt(0),
			GasProvided: 1000,
			Arguments:   [][]byte{[]byte("TOK-abcdef"), {1}, []byte("u")},
		},
		RecipientAddr: caller,
	}
	out, err := setURIs.ProcessBuiltinFunction(acnt, nil, vmInput)
	require.Nil(t, out)
	require.Equal(t, ErrNFTDoesNotHaveMetadata, err)

	modRoyalties, err := NewDCDTModifyRoyaltiesFunc(
		10,
		&mock.AccountsStub{},
		globalSettings,
		storageMissing,
		&mock.DCDTRoleHandlerStub{},
		enableFlagsForAdvisoryTests(FixRawHooksCopyGasLimitsFlag),
		&mock.MarshalizerMock{},
	)
	require.NoError(t, err)

	vmInputRoy := &vmcommon.ContractCallInput{
		VMInput: vmcommon.VMInput{
			CallerAddr:  caller,
			CallValue:   big.NewInt(0),
			GasProvided: 1000,
			Arguments:   [][]byte{[]byte("TOK-abcdef"), {1}, {10}},
		},
		RecipientAddr: caller,
	}
	out, err = modRoyalties.ProcessBuiltinFunction(acnt, nil, vmInputRoy)
	require.Nil(t, out)
	require.Equal(t, ErrNFTDoesNotHaveMetadata, err)

	// Cross-shard MultiDCDTNFTTransfer rejects <= MaxLengthForValueToOptTransfer marshaled NFT payload under flag,
	// while same-shard Value==1 transfers remain allowed.
	destOtherShard := bytes.Repeat([]byte{0x22}, 32)
	gogoMarshalizer := &marshal.GogoProtoMarshalizer{}
	makeMulti := func(dstShard uint32, flagOn bool) *dcdtNFTMultiTransfer {
		flags := []core.EnableEpochFlag{}
		if flagOn {
			flags = append(flags, FixRawHooksCopyGasLimitsFlag)
		}
		epochs := enableFlagsForAdvisoryTests(flags...)
		storage := &mock.DCDTNFTStorageHandlerStub{
			GetDCDTNFTTokenOnSenderCalled: func(_ vmcommon.UserAccountHandler, _ []byte, _ uint64) (*dcdt.DCDigitalToken, error) {
				return &dcdt.DCDigitalToken{
					Type:          uint32(core.NonFungible),
					Value:         big.NewInt(1),
					TokenMetaData: &dcdt.MetaData{Nonce: 1},
				}, nil
			},
			GetDCDTNFTTokenOnDestinationCalled: func(_ vmcommon.UserAccountHandler, _ []byte, _ uint64) (*dcdt.DCDigitalToken, bool, error) {
				return &dcdt.DCDigitalToken{Value: big.NewInt(0)}, true, nil
			},
			WasAlreadySentToDestinationShardAndUpdateStateCalled: func(_ []byte, _ uint64, _ []byte) (bool, error) {
				return false, nil
			},
		}
		shardCoord := &mock.ShardCoordinatorStub{
			SelfIdCalled: func() uint32 { return 0 },
			ComputeIdCalled: func(addr []byte) uint32 {
				if bytes.Equal(addr, destOtherShard) {
					return dstShard
				}
				return 0
			},
			SameShardCalled: func(_, _ []byte) bool {
				return dstShard == 0
			},
		}
		mt, errMT := NewDCDTNFTMultiTransferFunc(
			10,
			gogoMarshalizer,
			&mock.GlobalSettingsHandlerStub{},
			&mock.AccountsStub{
				LoadAccountCalled: func(addr []byte) (vmcommon.AccountHandler, error) {
					if dstShard == 0 {
						return mock.NewUserAccount(addr), nil
					}
					return nil, errors.New("cross-shard")
				},
			},
			shardCoord,
			vmcommon.BaseOperationCost{},
			epochs,
			&mock.DCDTRoleHandlerStub{},
			storage,
		)
		require.NoError(t, errMT)
		_ = mt.SetPayableChecker(&mock.PayableHandlerStub{
			IsPayableCalled: func(_ []byte) (bool, error) {
				return true, nil
			},
		})
		return mt
	}

	multiInputCross := &vmcommon.ContractCallInput{
		VMInput: vmcommon.VMInput{
			CallerAddr:  caller,
			CallValue:   big.NewInt(0),
			GasProvided: 1000,
			Arguments:   [][]byte{destOtherShard, {1}, []byte("TOK-abcdef"), {1}, {1}},
		},
		RecipientAddr: caller,
	}
	_, errCrossOn := makeMulti(1, true).ProcessBuiltinFunction(acnt, nil, multiInputCross)
	require.Equal(t, ErrInvalidMetadata, errCrossOn)

	outCrossOff, errCrossOff := makeMulti(1, false).ProcessBuiltinFunction(acnt, nil, multiInputCross)
	require.NoError(t, errCrossOff)
	require.NotNil(t, outCrossOff)

	outSameOn, errSameOn := makeMulti(0, true).ProcessBuiltinFunction(acnt, nil, multiInputCross)
	require.NoError(t, errSameOn)
	require.NotNil(t, outSameOn)

	// DynamicNFT with missing entry under flag fails with ErrNilDCDTData
	dynNFTSettings := &mock.GlobalSettingsHandlerStub{
		GetTokenTypeCalled: func(_ []byte) (uint32, error) {
			return uint32(core.DynamicNFT), nil
		},
	}
	storageNewDynNFT := &mock.DCDTNFTStorageHandlerStub{
		GetDCDTNFTTokenOnDestinationCalled: func(_ vmcommon.UserAccountHandler, _ []byte, _ uint64) (*dcdt.DCDigitalToken, bool, error) {
			return &dcdt.DCDigitalToken{Value: big.NewInt(0)}, true, nil
		},
	}
	setURIsDynNFT, err := NewDCDTSetNewURIsFunc(
		10,
		vmcommon.BaseOperationCost{StorePerByte: 1},
		&mock.AccountsStub{},
		dynNFTSettings,
		storageNewDynNFT,
		&mock.DCDTRoleHandlerStub{},
		enableFlagsForAdvisoryTests(FixRawHooksCopyGasLimitsFlag),
		&mock.MarshalizerMock{},
	)
	require.NoError(t, err)
	_, errDynNFT := setURIsDynNFT.ProcessBuiltinFunction(acnt, nil, vmInput)
	require.Equal(t, ErrNilDCDTData, errDynNFT)
}

func TestAdvisory_VMC05_PayableCheckPreservesCanonicalBehaviorOnMultiTransfer(t *testing.T) {
	t.Parallel()

	caller := bytes.Repeat([]byte{0x11}, 32)
	codelessSCDest := make([]byte, 32)
	codelessSCDest[31] = 1

	eoaDest := bytes.Repeat([]byte{0x22}, 32)

	payableHandler := &mock.PayableHandlerStub{
		IsPayableCalled: func(_ []byte) (bool, error) {
			return false, nil
		},
	}
	checker, err := NewPayableCheckFunc(payableHandler, enableFlagsForAdvisoryTests(FixRawHooksCopyGasLimitsFlag))
	require.NoError(t, err)

	vmInputNoCall := &vmcommon.ContractCallInput{
		Function: core.BuiltInFunctionMultiDCDTNFTTransfer,
		VMInput: vmcommon.VMInput{
			CallerAddr: caller,
			CallType:   vm.DirectCall,
			Arguments:  [][]byte{codelessSCDest, {1}, []byte("TOK-abcdef"), {0}, {1}},
		},
		RecipientAddr: caller,
	}
	require.False(t, checker.DetermineIsSCCallAfter(vmInputNoCall, codelessSCDest, 5))
	require.Equal(t, ErrAccountNotPayable, checker.CheckPayable(vmInputNoCall, codelessSCDest, 5))

	vmInputWithCall := &vmcommon.ContractCallInput{
		Function: core.BuiltInFunctionMultiDCDTNFTTransfer,
		VMInput: vmcommon.VMInput{
			CallerAddr: caller,
			CallType:   vm.DirectCall,
			Arguments:  [][]byte{codelessSCDest, {1}, []byte("TOK-abcdef"), {0}, {1}, []byte("dummyFunc")},
		},
		RecipientAddr: caller,
	}
	require.True(t, checker.DetermineIsSCCallAfter(vmInputWithCall, codelessSCDest, 5))
	require.NoError(t, checker.CheckPayable(vmInputWithCall, codelessSCDest, 5))

	require.False(t, checker.DetermineIsSCCallAfter(vmInputWithCall, eoaDest, 5))
	require.NoError(t, checker.CheckPayable(vmInputWithCall, eoaDest, 5))
}

func TestAdvisory_VMC06_AddURIEmptyURIMeteringAndExistingHeaderGas(t *testing.T) {
	t.Parallel()

	caller := bytes.Repeat([]byte{0x11}, 32)
	acnt := mock.NewUserAccount(caller)
	storage := &mock.DCDTNFTStorageHandlerStub{
		GetDCDTNFTTokenOnSenderCalled: func(_ vmcommon.UserAccountHandler, _ []byte, _ uint64) (*dcdt.DCDigitalToken, error) {
			return &dcdt.DCDigitalToken{
				Type:  uint32(core.NonFungibleV2),
				Value: big.NewInt(1),
				TokenMetaData: &dcdt.MetaData{
					Nonce: 1,
					URIs:  [][]byte{[]byte("existing1"), []byte("existing2")},
				},
			}, nil
		},
		SaveDCDTNFTTokenCalled: func(_ []byte, _ vmcommon.UserAccountHandler, _ []byte, _ uint64, _ *dcdt.DCDigitalToken, _ vmcommon.NftSaveArgs) ([]byte, error) {
			return nil, nil
		},
	}

	addURI, err := NewDCDTNFTAddUriFunc(
		10,
		vmcommon.BaseOperationCost{StorePerByte: 100, DataCopyPerByte: 5},
		storage,
		&mock.GlobalSettingsHandlerStub{},
		&mock.DCDTRoleHandlerStub{},
		enableFlagsForAdvisoryTests(FixRawHooksCopyGasLimitsFlag),
		&mock.MarshalizerMock{},
	)
	require.NoError(t, err)

	// 2 empty URIs => 2 * 2 * 100 = 400 store gas; 2 existing URIs => 2 * 24 * 5 = 240 copy gas; funcGasCost = 10 => total 650
	vmInput := &vmcommon.ContractCallInput{
		VMInput: vmcommon.VMInput{
			CallerAddr:  caller,
			CallValue:   big.NewInt(0),
			GasProvided: 649,
			Arguments:   [][]byte{[]byte("TOK-abcdef"), {1}, {}, {}},
		},
		RecipientAddr: caller,
	}
	out, err := addURI.ProcessBuiltinFunction(acnt, nil, vmInput)
	require.Nil(t, out)
	require.Equal(t, ErrNotEnoughGas, err)

	vmInput.GasProvided = 700
	out, err = addURI.ProcessBuiltinFunction(acnt, nil, vmInput)
	require.NoError(t, err)
	require.Equal(t, uint64(50), out.GasRemaining)

	t.Run("uint64 gas multiplication/addition overflow returns ErrNotEnoughGas", func(t *testing.T) {
		t.Parallel()

		addURIOverflowStore, errNew := NewDCDTNFTAddUriFunc(
			10,
			vmcommon.BaseOperationCost{StorePerByte: math.MaxUint64/2 + 1, DataCopyPerByte: 5},
			storage,
			&mock.GlobalSettingsHandlerStub{},
			&mock.DCDTRoleHandlerStub{},
			enableFlagsForAdvisoryTests(FixRawHooksCopyGasLimitsFlag),
			&mock.MarshalizerMock{},
		)
		require.NoError(t, errNew)

		outOv, errOv := addURIOverflowStore.ProcessBuiltinFunction(acnt, nil, &vmcommon.ContractCallInput{
			VMInput: vmcommon.VMInput{
				CallerAddr:  caller,
				CallValue:   big.NewInt(0),
				GasProvided: math.MaxUint64,
				Arguments:   [][]byte{[]byte("TOK-abcdef"), {1}, {}},
			},
			RecipientAddr: caller,
		})
		require.Nil(t, outOv)
		require.Equal(t, ErrNotEnoughGas, errOv)

		addURIOverflowCopy, errNew := NewDCDTNFTAddUriFunc(
			10,
			vmcommon.BaseOperationCost{StorePerByte: 100, DataCopyPerByte: math.MaxUint64/48 + 1},
			storage,
			&mock.GlobalSettingsHandlerStub{},
			&mock.DCDTRoleHandlerStub{},
			enableFlagsForAdvisoryTests(FixRawHooksCopyGasLimitsFlag),
			&mock.MarshalizerMock{},
		)
		require.NoError(t, errNew)

		outOv, errOv = addURIOverflowCopy.ProcessBuiltinFunction(acnt, nil, &vmcommon.ContractCallInput{
			VMInput: vmcommon.VMInput{
				CallerAddr:  caller,
				CallValue:   big.NewInt(0),
				GasProvided: math.MaxUint64,
				Arguments:   [][]byte{[]byte("TOK-abcdef"), {1}, {}},
			},
			RecipientAddr: caller,
		})
		require.Nil(t, outOv)
		require.Equal(t, ErrNotEnoughGas, errOv)

		addURIOverflowSum, errNew := NewDCDTNFTAddUriFunc(
			math.MaxUint64-10,
			vmcommon.BaseOperationCost{StorePerByte: 100, DataCopyPerByte: 5},
			storage,
			&mock.GlobalSettingsHandlerStub{},
			&mock.DCDTRoleHandlerStub{},
			enableFlagsForAdvisoryTests(FixRawHooksCopyGasLimitsFlag),
			&mock.MarshalizerMock{},
		)
		require.NoError(t, errNew)

		outOv, errOv = addURIOverflowSum.ProcessBuiltinFunction(acnt, nil, &vmcommon.ContractCallInput{
			VMInput: vmcommon.VMInput{
				CallerAddr:  caller,
				CallValue:   big.NewInt(0),
				GasProvided: math.MaxUint64,
				Arguments:   [][]byte{[]byte("TOK-abcdef"), {1}, {}},
			},
			RecipientAddr: caller,
		})
		require.Nil(t, outOv)
		require.Equal(t, ErrNotEnoughGas, errOv)
	})
}

func TestAdvisory_VMC07_FreezeWipeRejectsSystemAccount(t *testing.T) {
	t.Parallel()

	sysAcc := mock.NewUserAccount(vmcommon.SystemAccountAddress)
	for _, tc := range []struct {
		name   string
		freeze bool
		unfree bool
	}{
		{name: "DCDTFreeze", freeze: true, unfree: false},
		{name: "DCDTUnFreeze", freeze: false, unfree: true},
		{name: "DCDTWipe", freeze: false, unfree: false},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fw, err := NewDCDTFreezeWipeFunc(
				createNewDCDTDataStorageHandler(),
				enableFlagsForAdvisoryTests(FixRawHooksCopyGasLimitsFlag),
				&mock.MarshalizerMock{},
				tc.freeze,
				tc.unfree,
			)
			require.NoError(t, err)

			vmInput := &vmcommon.ContractCallInput{
				VMInput: vmcommon.VMInput{
					CallerAddr: core.DCDTSCAddress,
					CallValue:  big.NewInt(0),
					Arguments:  [][]byte{[]byte("TOK-abcdef")},
				},
				RecipientAddr: vmcommon.SystemAccountAddress,
			}
			out, err := fw.ProcessBuiltinFunction(nil, sysAcc, vmInput)
			require.Nil(t, out)
			require.Equal(t, ErrInvalidRcvAddr, err)
		})
	}
}

func TestAdvisory_VMC08_MetadataReservedAndZeroBurnAddQuantity(t *testing.T) {
	t.Parallel()

	caller := bytes.Repeat([]byte{0x11}, 32)
	acnt := mock.NewUserAccount(caller)

	t.Run("DCDTNFTBurn rejects zero quantity and keeps DynamicSFT metadata on zero liquidity", func(t *testing.T) {
		t.Parallel()

		var capturedKeepOnSave, capturedKeepOnLiq bool
		storage := &mock.DCDTNFTStorageHandlerStub{
			GetDCDTNFTTokenOnSenderCalled: func(_ vmcommon.UserAccountHandler, _ []byte, _ uint64) (*dcdt.DCDigitalToken, error) {
				return &dcdt.DCDigitalToken{
					Type:          uint32(core.DynamicSFT),
					Value:         big.NewInt(5),
					TokenMetaData: &dcdt.MetaData{Nonce: 1},
				}, nil
			},
			SaveDCDTNFTTokenCalled: func(_ []byte, _ vmcommon.UserAccountHandler, _ []byte, _ uint64, _ *dcdt.DCDigitalToken, props vmcommon.NftSaveArgs) ([]byte, error) {
				capturedKeepOnSave = props.KeepMetaDataOnZeroLiquidity
				return nil, nil
			},
			AddToLiquiditySystemAccCalled: func(_ []byte, _ uint32, _ uint64, _ *big.Int, keep bool) error {
				capturedKeepOnLiq = keep
				return nil
			},
		}
		burnFunc, err := NewDCDTNFTBurnFuncWithEnableEpochs(
			10,
			storage,
			&mock.GlobalSettingsHandlerStub{IsBurnForAllCalled: func(_ []byte) bool { return true }},
			&mock.DCDTRoleHandlerStub{},
			enableFlagsForAdvisoryTests(FixRawHooksCopyGasLimitsFlag),
		)
		require.NoError(t, err)

		vmInputZero := &vmcommon.ContractCallInput{
			VMInput: vmcommon.VMInput{
				CallerAddr:  caller,
				CallValue:   big.NewInt(0),
				GasProvided: 100,
				Arguments:   [][]byte{[]byte("TOK-abcdef"), {1}, {}},
			},
			RecipientAddr: caller,
		}
		out, err := burnFunc.ProcessBuiltinFunction(acnt, nil, vmInputZero)
		require.Nil(t, out)
		require.Equal(t, ErrInvalidNFTQuantity, err)

		vmInputValid := &vmcommon.ContractCallInput{
			VMInput: vmcommon.VMInput{
				CallerAddr:  caller,
				CallValue:   big.NewInt(0),
				GasProvided: 100,
				Arguments:   [][]byte{[]byte("TOK-abcdef"), {1}, {5}},
			},
			RecipientAddr: caller,
		}
		out, err = burnFunc.ProcessBuiltinFunction(acnt, nil, vmInputValid)
		require.NoError(t, err)
		require.NotNil(t, out)
		require.False(t, capturedKeepOnSave)
		require.True(t, capturedKeepOnLiq)

		// Pre-conversion SemiFungible holder upgraded during SaveDCDTNFTToken still keeps system metadata
		var upgradedKeepOnSave, upgradedKeepOnLiq bool
		storageUpgrade := &mock.DCDTNFTStorageHandlerStub{
			GetDCDTNFTTokenOnSenderCalled: func(_ vmcommon.UserAccountHandler, _ []byte, _ uint64) (*dcdt.DCDigitalToken, error) {
				return &dcdt.DCDigitalToken{
					Type:          uint32(core.SemiFungible),
					Value:         big.NewInt(5),
					TokenMetaData: &dcdt.MetaData{Nonce: 1},
				}, nil
			},
			SaveDCDTNFTTokenCalled: func(_ []byte, _ vmcommon.UserAccountHandler, _ []byte, _ uint64, d *dcdt.DCDigitalToken, props vmcommon.NftSaveArgs) ([]byte, error) {
				upgradedKeepOnSave = props.KeepMetaDataOnZeroLiquidity
				d.Type = uint32(core.DynamicSFT)
				return nil, nil
			},
			AddToLiquiditySystemAccCalled: func(_ []byte, tokenType uint32, _ uint64, _ *big.Int, keep bool) error {
				require.Equal(t, uint32(core.DynamicSFT), tokenType)
				upgradedKeepOnLiq = keep
				return nil
			},
		}
		burnUpgrade, err := NewDCDTNFTBurnFuncWithEnableEpochs(
			10,
			storageUpgrade,
			&mock.GlobalSettingsHandlerStub{IsBurnForAllCalled: func(_ []byte) bool { return true }},
			&mock.DCDTRoleHandlerStub{},
			enableFlagsForAdvisoryTests(FixRawHooksCopyGasLimitsFlag),
		)
		require.NoError(t, err)
		out, err = burnUpgrade.ProcessBuiltinFunction(acnt, nil, vmInputValid)
		require.NoError(t, err)
		require.NotNil(t, out)
		require.False(t, upgradedKeepOnSave)
		require.True(t, upgradedKeepOnLiq)

		_, errNilEpochs := NewDCDTNFTBurnFuncWithEnableEpochs(10, storage, &mock.GlobalSettingsHandlerStub{}, &mock.DCDTRoleHandlerStub{}, nil)
		require.Equal(t, ErrNilEnableEpochsHandler, errNilEpochs)
	})

	t.Run("DCDTNFTAddQuantity rejects zero quantity", func(t *testing.T) {
		t.Parallel()

		storage := &mock.DCDTNFTStorageHandlerStub{
			GetDCDTNFTTokenOnSenderCalled: func(_ vmcommon.UserAccountHandler, _ []byte, _ uint64) (*dcdt.DCDigitalToken, error) {
				return &dcdt.DCDigitalToken{
					Type:          uint32(core.SemiFungible),
					Value:         big.NewInt(5),
					TokenMetaData: &dcdt.MetaData{Nonce: 1},
				}, nil
			},
		}
		addQty, err := NewDCDTNFTAddQuantityFunc(
			10,
			storage,
			&mock.GlobalSettingsHandlerStub{},
			&mock.DCDTRoleHandlerStub{},
			enableFlagsForAdvisoryTests(FixRawHooksCopyGasLimitsFlag),
		)
		require.NoError(t, err)

		vmInputZero := &vmcommon.ContractCallInput{
			VMInput: vmcommon.VMInput{
				CallerAddr:  caller,
				CallValue:   big.NewInt(0),
				GasProvided: 100,
				Arguments:   [][]byte{[]byte("TOK-abcdef"), {1}, {}},
			},
			RecipientAddr: caller,
		}
		out, err := addQty.ProcessBuiltinFunction(acnt, nil, vmInputZero)
		require.Nil(t, out)
		require.Equal(t, ErrInvalidNFTQuantity, err)
	})

	t.Run("dcdtDataStorage preserves Reserved on system account rewrite and loads dynamic Reserved for legacy holder", func(t *testing.T) {
		t.Parallel()

		sysAcc := mock.NewUserAccount(vmcommon.SystemAccountAddress)
		accounts := &mock.AccountsStub{
			LoadAccountCalled: func(addr []byte) (vmcommon.AccountHandler, error) {
				if bytes.Equal(addr, vmcommon.SystemAccountAddress) {
					return sysAcc, nil
				}
				return acnt, nil
			},
		}
		ds := createNewDCDTDataStorageHandlerWithArgs(
			&mock.GlobalSettingsHandlerStub{},
			accounts,
			enableFlagsForAdvisoryTests(FixRawHooksCopyGasLimitsFlag),
		)

		tokenKey := append([]byte(baseDCDTKeyPrefix), []byte("TOK-abcdef")...)
		nftKey := computeDCDTNFTTokenKey(tokenKey, 1)

		// 1) Classic v1 NonFungible rewrite preserves Reserved = []byte{1}
		existingSys := &dcdt.DCDigitalToken{
			Type:          uint32(core.NonFungible),
			Value:         big.NewInt(1),
			TokenMetaData: &dcdt.MetaData{Nonce: 1, Name: []byte("old")},
			Reserved:      []byte{1},
		}
		rawSys, _ := ds.marshaller.Marshal(existingSys)
		_ = sysAcc.AccountDataHandler().SaveKeyValue(nftKey, rawSys)

		updated := &dcdt.DCDigitalToken{
			Type:          uint32(core.NonFungible),
			Value:         big.NewInt(1),
			TokenMetaData: &dcdt.MetaData{Nonce: 1, Name: []byte("new")},
		}
		_, err := ds.SaveDCDTNFTToken(caller, acnt, tokenKey, 1, updated, vmcommon.NftSaveArgs{MustUpdateAllFields: true})
		require.NoError(t, err)

		savedRaw, _, _ := sysAcc.AccountDataHandler().RetrieveValue(nftKey)
		savedSys := &dcdt.DCDigitalToken{}
		require.NoError(t, ds.marshaller.Unmarshal(savedSys, savedRaw))
		require.Equal(t, []byte{1}, savedSys.Reserved)

		// 2) Legacy SemiFungible holder entry loads DynamicSFT Reserved version from system account
		dynVer := []byte{0x08, 0x0a}
		dynSys := &dcdt.DCDigitalToken{
			Type:          uint32(core.DynamicSFT),
			Value:         big.NewInt(10),
			TokenMetaData: &dcdt.MetaData{Nonce: 2, Name: []byte("v2")},
			Reserved:      dynVer,
		}
		rawDynSys, _ := ds.marshaller.Marshal(dynSys)
		nftKey2 := computeDCDTNFTTokenKey(tokenKey, 2)
		_ = sysAcc.AccountDataHandler().SaveKeyValue(nftKey2, rawDynSys)

		legacyHolder := &dcdt.DCDigitalToken{
			Type:  uint32(core.SemiFungible),
			Value: big.NewInt(3),
		}
		rawHolder, _ := ds.marshaller.Marshal(legacyHolder)
		_ = acnt.AccountDataHandler().SaveKeyValue(nftKey2, rawHolder)

		loaded, _, err := ds.GetDCDTNFTTokenOnDestination(acnt, tokenKey, 2)
		require.NoError(t, err)
		require.Equal(t, dynVer, loaded.Reserved)

		// 3) SystemAccount holding pre-conversion SemiFungible Type + updated MetaDataVersion Reserved
		sysAccLegacyTyped := &dcdt.DCDigitalToken{
			Type:          uint32(core.SemiFungible),
			Value:         big.NewInt(10),
			TokenMetaData: &dcdt.MetaData{Nonce: 3, Name: []byte("updated-legacy-type")},
			Reserved:      dynVer,
		}
		rawSysLegacyTyped, _ := ds.marshaller.Marshal(sysAccLegacyTyped)
		nftKey3 := computeDCDTNFTTokenKey(tokenKey, 3)
		_ = sysAcc.AccountDataHandler().SaveKeyValue(nftKey3, rawSysLegacyTyped)
		_ = acnt.AccountDataHandler().SaveKeyValue(nftKey3, rawHolder)

		loadedLegacyTyped, _, err := ds.GetDCDTNFTTokenOnDestination(acnt, tokenKey, 3)
		require.NoError(t, err)
		require.Equal(t, dynVer, loadedLegacyTyped.Reserved)

		// 4) Zero-delta AddToLiquiditySystemAcc preserves existing zero-value dynamic entry on SystemAccount
		zeroSysDyn := &dcdt.DCDigitalToken{
			Type:          uint32(core.DynamicSFT),
			Value:         big.NewInt(0),
			TokenMetaData: &dcdt.MetaData{Nonce: 4, Name: []byte("kept")},
			Reserved:      dynVer,
		}
		rawZeroSysDyn, _ := ds.marshaller.Marshal(zeroSysDyn)
		nftKey4 := computeDCDTNFTTokenKey(tokenKey, 4)
		_ = sysAcc.AccountDataHandler().SaveKeyValue(nftKey4, rawZeroSysDyn)
		err = ds.AddToLiquiditySystemAcc(tokenKey, uint32(core.DynamicSFT), 4, big.NewInt(0), true)
		require.NoError(t, err)
		retainedRaw, _, _ := sysAcc.AccountDataHandler().RetrieveValue(nftKey4)
		require.NotEmpty(t, retainedRaw)
	})
}

func TestAdvisory_CrossShardNFTMetadataPersistGas(t *testing.T) {
	t.Parallel()

	gogoMarshalizer := &marshal.GogoProtoMarshalizer{}
	sender := bytes.Repeat([]byte{0x11}, 32)
	dest := bytes.Repeat([]byte{0x22}, 32)
	const (
		funcGasCost   = uint64(200_000)
		dataCopyCost  = uint64(50)
		persistCost   = uint64(1_000)
		gasProvidedHi = uint64(2_000_000_000)
	)
	gasCfg := vmcommon.BaseOperationCost{
		DataCopyPerByte: dataCopyCost,
		PersistPerByte:  persistCost,
	}

	makeStorageWithTokens := func(tokens map[uint64]*dcdt.DCDigitalToken) vmcommon.DCDTNFTStorageHandler {
		return &mock.DCDTNFTStorageHandlerStub{
			GetDCDTNFTTokenOnSenderCalled: func(_ vmcommon.UserAccountHandler, _ []byte, nonce uint64) (*dcdt.DCDigitalToken, error) {
				tok, ok := tokens[nonce]
				if !ok {
					return nil, ErrNFTTokenDoesNotExist
				}
				return &dcdt.DCDigitalToken{
					Type:          tok.Type,
					Value:         new(big.Int).Set(tok.Value),
					TokenMetaData: tok.TokenMetaData,
				}, nil
			},
			SaveDCDTNFTTokenCalled: func(_ []byte, _ vmcommon.UserAccountHandler, _ []byte, _ uint64, _ *dcdt.DCDigitalToken, _ vmcommon.NftSaveArgs) ([]byte, error) {
				return nil, nil
			},
			GetDCDTNFTTokenOnDestinationCalled: func(_ vmcommon.UserAccountHandler, _ []byte, _ uint64) (*dcdt.DCDigitalToken, bool, error) {
				return &dcdt.DCDigitalToken{Value: big.NewInt(0)}, true, nil
			},
			WasAlreadySentToDestinationShardAndUpdateStateCalled: func(_ []byte, _ uint64, _ []byte) (bool, error) {
				return false, nil
			},
		}
	}

	makeShardCoord := func(dstShard uint32) vmcommon.Coordinator {
		return &mock.ShardCoordinatorStub{
			SelfIdCalled: func() uint32 { return 0 },
			ComputeIdCalled: func(addr []byte) uint32 {
				if bytes.Equal(addr, dest) {
					return dstShard
				}
				return 0
			},
			SameShardCalled: func(_, _ []byte) bool {
				return dstShard == 0
			},
		}
	}

	makeEpochs := func(flagOn bool, extra ...core.EnableEpochFlag) vmcommon.EnableEpochsHandler {
		if flagOn {
			extra = append(extra, FixRawHooksCopyGasLimitsFlag)
		}
		return enableFlagsForAdvisoryTests(extra...)
	}

	makeAccounts := func(dstShard uint32) vmcommon.AccountsAdapter {
		return &mock.AccountsStub{
			LoadAccountCalled: func(addr []byte) (vmcommon.AccountHandler, error) {
				if dstShard == 0 {
					return mock.NewUserAccount(addr), nil
				}
				return nil, errors.New("cross-shard")
			},
		}
	}

	marshalSize := func(tok *dcdt.DCDigitalToken) uint64 {
		raw, err := gogoMarshalizer.Marshal(&dcdt.DCDigitalToken{
			Type:          tok.Type,
			Value:         big.NewInt(1),
			TokenMetaData: tok.TokenMetaData,
		})
		require.NoError(t, err)
		return uint64(len(raw))
	}

	smallToken := &dcdt.DCDigitalToken{
		Type:  uint32(core.SemiFungible),
		Value: big.NewInt(11),
		TokenMetaData: &dcdt.MetaData{
			Nonce:   1,
			Name:    []byte("small"),
			Creator: sender,
			URIs:    [][]byte{bytes.Repeat([]byte("u"), 100)},
		},
	}
	require.LessOrEqual(t, marshalSize(smallToken), maxFreeCrossShardNFTMetadataBytes)

	largeAttackSFT := &dcdt.DCDigitalToken{
		Type:  uint32(core.SemiFungible),
		Value: big.NewInt(11),
		TokenMetaData: &dcdt.MetaData{
			Nonce:   2,
			Name:    []byte("sft"),
			Creator: sender,
			URIs:    [][]byte{bytes.Repeat([]byte("a"), 393_000)},
		},
	}
	largeAttackLen := marshalSize(largeAttackSFT)
	require.Greater(t, largeAttackLen, maxFreeCrossShardNFTMetadataBytes)

	mediumToken1 := &dcdt.DCDigitalToken{
		Type:  uint32(core.NonFungible),
		Value: big.NewInt(1),
		TokenMetaData: &dcdt.MetaData{
			Nonce:   3,
			Name:    []byte("m1"),
			Creator: sender,
			URIs:    [][]byte{bytes.Repeat([]byte("b"), 250)},
		},
	}
	mediumToken2 := &dcdt.DCDigitalToken{
		Type:  uint32(core.NonFungible),
		Value: big.NewInt(1),
		TokenMetaData: &dcdt.MetaData{
			Nonce:   4,
			Name:    []byte("m2"),
			Creator: sender,
			URIs:    [][]byte{bytes.Repeat([]byte("c"), 250)},
		},
	}
	mediumToken3 := &dcdt.DCDigitalToken{
		Type:  uint32(core.NonFungible),
		Value: big.NewInt(1),
		TokenMetaData: &dcdt.MetaData{
			Nonce:   5,
			Name:    []byte("m3"),
			Creator: sender,
			URIs:    [][]byte{bytes.Repeat([]byte("d"), 250)},
		},
	}
	mediumLenSum := marshalSize(mediumToken1) + marshalSize(mediumToken2) + marshalSize(mediumToken3)
	require.Less(t, marshalSize(mediumToken1), maxFreeCrossShardNFTMetadataBytes)
	require.Greater(t, mediumLenSum, maxFreeCrossShardNFTMetadataBytes)

	tokens := map[uint64]*dcdt.DCDigitalToken{
		1: smallToken,
		2: largeAttackSFT,
		3: mediumToken1,
		4: mediumToken2,
		5: mediumToken3,
	}

	t.Run("DCDTNFTTransfer", func(t *testing.T) {
		t.Parallel()

		testCases := []struct {
			name            string
			dstShard        uint32
			flagOn          bool
			nonce           uint64
			gasProvided     uint64
			returnWithError bool
			expectedErr     error
			expectedUsed    uint64
		}{
			{
				name:         "cross-shard small NFT <= 512B has 0 persist gas (flag on)",
				dstShard:     1,
				flagOn:       true,
				nonce:        1,
				gasProvided:  10_000_000,
				expectedUsed: funcGasCost + marshalSize(smallToken)*dataCopyCost,
			},
			{
				name:        "cross-shard 393KB SFT blocked under 600M gas cap (flag on)",
				dstShard:    1,
				flagOn:      true,
				nonce:       2,
				gasProvided: 600_000_000,
				expectedErr: ErrNotEnoughGas,
			},
			{
				name:        "cross-shard 393KB SFT exact gas consumed with sufficient gas (flag on)",
				dstShard:    1,
				flagOn:      true,
				nonce:       2,
				gasProvided: gasProvidedHi,
				expectedUsed: funcGasCost +
					largeAttackLen*dataCopyCost +
					2*(largeAttackLen-maxFreeCrossShardNFTMetadataBytes)*persistCost,
			},
			{
				name:         "cross-shard 393KB SFT cheap without flag (baseline vulnerability)",
				dstShard:     1,
				flagOn:       false,
				nonce:        2,
				gasProvided:  600_000_000,
				expectedUsed: funcGasCost + largeAttackLen*dataCopyCost,
			},
			{
				name:         "intra-shard large NFT has 0 persist gas even with flag on",
				dstShard:     0,
				flagOn:       true,
				nonce:        2,
				gasProvided:  50_000_000,
				expectedUsed: funcGasCost + largeAttackLen*dataCopyCost,
			},
			{
				name:            "ReturnCallAfterError skips gas charge",
				dstShard:        1,
				flagOn:          true,
				nonce:           2,
				gasProvided:     123_456,
				returnWithError: true,
				expectedUsed:    0,
			},
		}

		for _, tc := range testCases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				var extraFlags []core.EnableEpochFlag
				if tc.returnWithError {
					extraFlags = append(extraFlags, REWAInDCDTMultiTransferFlag)
				}
				acnt := mock.NewUserAccount(sender)
				nftTransfer, err := NewDCDTNFTTransferFunc(
					funcGasCost,
					gogoMarshalizer,
					&mock.GlobalSettingsHandlerStub{},
					makeAccounts(tc.dstShard),
					makeShardCoord(tc.dstShard),
					gasCfg,
					&mock.DCDTRoleHandlerStub{},
					makeStorageWithTokens(tokens),
					makeEpochs(tc.flagOn, extraFlags...),
				)
				require.NoError(t, err)
				_ = nftTransfer.SetPayableChecker(&mock.PayableHandlerStub{
					IsPayableCalled: func(_ []byte) (bool, error) { return true, nil },
				})

				vmInput := &vmcommon.ContractCallInput{
					VMInput: vmcommon.VMInput{
						CallerAddr:           sender,
						CallValue:            big.NewInt(0),
						GasProvided:          tc.gasProvided,
						ReturnCallAfterError: tc.returnWithError,
						Arguments:            [][]byte{[]byte("SFT-abcdef"), {byte(tc.nonce)}, {1}, dest},
					},
					RecipientAddr: sender,
				}
				out, err := nftTransfer.ProcessBuiltinFunction(acnt, nil, vmInput)
				if tc.expectedErr != nil {
					require.Nil(t, out)
					require.Equal(t, tc.expectedErr, err)
					return
				}
				require.NoError(t, err)
				require.NotNil(t, out)
				require.Equal(t, tc.expectedUsed, tc.gasProvided-out.GasRemaining)
			})
		}
	})

	t.Run("MultiDCDTNFTTransfer", func(t *testing.T) {
		t.Parallel()

		testCases := []struct {
			name            string
			dstShard        uint32
			flagOn          bool
			nonces          []uint64
			gasProvided     uint64
			returnWithError bool
			expectedErr     error
			expectedUsed    uint64
		}{
			{
				name:         "cross-shard small NFT <= 512B has 0 persist gas (flag on)",
				dstShard:     1,
				flagOn:       true,
				nonces:       []uint64{1},
				gasProvided:  10_000_000,
				expectedUsed: funcGasCost + marshalSize(smallToken)*dataCopyCost,
			},
			{
				name:        "cross-shard 393KB SFT blocked under 600M gas cap (flag on)",
				dstShard:    1,
				flagOn:      true,
				nonces:      []uint64{2},
				gasProvided: 600_000_000,
				expectedErr: ErrNotEnoughGas,
			},
			{
				name:        "cross-shard 393KB SFT exact gas consumed with sufficient gas (flag on)",
				dstShard:    1,
				flagOn:      true,
				nonces:      []uint64{2},
				gasProvided: gasProvidedHi,
				expectedUsed: funcGasCost +
					largeAttackLen*dataCopyCost +
					2*(largeAttackLen-maxFreeCrossShardNFTMetadataBytes)*persistCost,
			},
			{
				name:         "cross-shard 393KB SFT cheap without flag (baseline vulnerability)",
				dstShard:     1,
				flagOn:       false,
				nonces:       []uint64{2},
				gasProvided:  600_000_000,
				expectedUsed: funcGasCost + largeAttackLen*dataCopyCost,
			},
			{
				name:        "cross-shard 3x ~300B NFTs share single 512B free budget",
				dstShard:    1,
				flagOn:      true,
				nonces:      []uint64{3, 4, 5},
				gasProvided: 50_000_000,
				expectedUsed: 3*funcGasCost +
					mediumLenSum*dataCopyCost +
					2*(mediumLenSum-maxFreeCrossShardNFTMetadataBytes)*persistCost,
			},
			{
				name:         "intra-shard 3x ~300B NFTs have 0 persist gas even with flag on",
				dstShard:     0,
				flagOn:       true,
				nonces:       []uint64{3, 4, 5},
				gasProvided:  50_000_000,
				expectedUsed: 3*funcGasCost + mediumLenSum*dataCopyCost,
			},
			{
				name:            "ReturnCallAfterError skips gas charge",
				dstShard:        1,
				flagOn:          true,
				nonces:          []uint64{2},
				gasProvided:     123_456,
				returnWithError: true,
				expectedUsed:    0,
			},
		}

		for _, tc := range testCases {
			tc := tc
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				var extraFlags []core.EnableEpochFlag
				if tc.returnWithError {
					extraFlags = append(extraFlags, REWAInDCDTMultiTransferFlag)
				}
				acnt := mock.NewUserAccount(sender)
				multiTransfer, err := NewDCDTNFTMultiTransferFunc(
					funcGasCost,
					gogoMarshalizer,
					&mock.GlobalSettingsHandlerStub{},
					makeAccounts(tc.dstShard),
					makeShardCoord(tc.dstShard),
					gasCfg,
					makeEpochs(tc.flagOn, extraFlags...),
					&mock.DCDTRoleHandlerStub{},
					makeStorageWithTokens(tokens),
				)
				require.NoError(t, err)
				_ = multiTransfer.SetPayableChecker(&mock.PayableHandlerStub{
					IsPayableCalled: func(_ []byte) (bool, error) { return true, nil },
				})

				args := [][]byte{dest, {byte(len(tc.nonces))}}
				for _, nonce := range tc.nonces {
					args = append(args, []byte("SFT-abcdef"), []byte{byte(nonce)}, []byte{1})
				}
				vmInput := &vmcommon.ContractCallInput{
					VMInput: vmcommon.VMInput{
						CallerAddr:           sender,
						CallValue:            big.NewInt(0),
						GasProvided:          tc.gasProvided,
						ReturnCallAfterError: tc.returnWithError,
						Arguments:            args,
					},
					RecipientAddr: sender,
				}
				out, err := multiTransfer.ProcessBuiltinFunction(acnt, nil, vmInput)
				if tc.expectedErr != nil {
					require.Nil(t, out)
					require.Equal(t, tc.expectedErr, err)
					return
				}
				require.NoError(t, err)
				require.NotNil(t, out)
				require.Equal(t, tc.expectedUsed, tc.gasProvided-out.GasRemaining)
			})
		}
	})

	t.Run("computeCrossShardNFTDataGas overflow boundary", func(t *testing.T) {
		t.Parallel()

		_, ok := computeCrossShardNFTDataGas(2, 0, true, true, vmcommon.BaseOperationCost{DataCopyPerByte: math.MaxUint64})
		require.False(t, ok)

		_, ok = computeCrossShardNFTDataGas(10, math.MaxUint64-5, true, true, gasCfg)
		require.False(t, ok)

		_, ok = computeCrossShardNFTDataGas(math.MaxUint64/2+1, 512, true, true, gasCfg)
		require.False(t, ok)

		_, ok = computeCrossShardNFTDataGas(600, 0, true, true, vmcommon.BaseOperationCost{
			DataCopyPerByte: 1,
			PersistPerByte:  math.MaxUint64/100 + 1,
		})
		require.False(t, ok)
	})
}
