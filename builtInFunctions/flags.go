package builtInFunctions

import (
	"github.com/DharitriCore/drt-go-chain-core/core"
	vmcommon "github.com/DharitriCore/drt-go-chain-vm-common"
)

// Enable epoch flags definitions
const (
	GlobalMintBurnFlag                          core.EnableEpochFlag = "GlobalMintBurnFlag"
	DCDTTransferRoleFlag                        core.EnableEpochFlag = "DCDTTransferRoleFlag"
	CheckFunctionArgumentFlag                   core.EnableEpochFlag = "CheckFunctionArgumentFlag"
	CheckCorrectTokenIDForTransferRoleFlag      core.EnableEpochFlag = "CheckCorrectTokenIDForTransferRoleFlag"
	FixAsyncCallbackCheckFlag                   core.EnableEpochFlag = "FixAsyncCallbackCheckFlag"
	SaveToSystemAccountFlag                     core.EnableEpochFlag = "SaveToSystemAccountFlag"
	CheckFrozenCollectionFlag                   core.EnableEpochFlag = "CheckFrozenCollectionFlag"
	SendAlwaysFlag                              core.EnableEpochFlag = "SendAlwaysFlag"
	ValueLengthCheckFlag                        core.EnableEpochFlag = "ValueLengthCheckFlag"
	CheckTransferFlag                           core.EnableEpochFlag = "CheckTransferFlag"
	DCDTNFTImprovementV1Flag                    core.EnableEpochFlag = "DCDTNFTImprovementV1Flag"
	FixOldTokenLiquidityFlag                    core.EnableEpochFlag = "FixOldTokenLiquidityFlag"
	WipeSingleNFTLiquidityDecreaseFlag          core.EnableEpochFlag = "WipeSingleNFTLiquidityDecreaseFlag"
	AlwaysSaveTokenMetaDataFlag                 core.EnableEpochFlag = "AlwaysSaveTokenMetaDataFlag"
	SetGuardianFlag                             core.EnableEpochFlag = "SetGuardianFlag"
	ConsistentTokensValuesLengthCheckFlag       core.EnableEpochFlag = "ConsistentTokensValuesLengthCheckFlag"
	ChangeUsernameFlag                          core.EnableEpochFlag = "ChangeUsernameFlag"
	AutoBalanceDataTriesFlag                    core.EnableEpochFlag = "AutoBalanceDataTriesFlag"
	ScToScLogEventFlag                          core.EnableEpochFlag = "ScToScLogEventFlag"
	FixGasRemainingForSaveKeyValueFlag          core.EnableEpochFlag = "FixGasRemainingForSaveKeyValueFlag"
	IsChangeOwnerAddressCrossShardThroughSCFlag core.EnableEpochFlag = "IsChangeOwnerAddressCrossShardThroughSCFlag"
	MigrateDataTrieFlag                         core.EnableEpochFlag = "MigrateDataTrieFlag"
	DynamicDcdtFlag                             core.EnableEpochFlag = "DynamicDcdtFlag"
	REWAInDCDTMultiTransferFlag                 core.EnableEpochFlag = "REWAInDCDTMultiTransferFlag"
	FixCorrectSmallIntAndGasLimitsFlag          core.EnableEpochFlag = "FixCorrectSmallIntAndGasLimitsFlag"
	FixRawHooksCopyGasLimitsFlag                core.EnableEpochFlag = vmcommon.FixRawHooksCopyGasLimitsFlag
)

// allFlags must have all flags used by drt-go-chain-vm-common in the current version
var allFlags = []core.EnableEpochFlag{
	GlobalMintBurnFlag,
	DCDTTransferRoleFlag,
	CheckFunctionArgumentFlag,
	CheckCorrectTokenIDForTransferRoleFlag,
	FixAsyncCallbackCheckFlag,
	SaveToSystemAccountFlag,
	CheckFrozenCollectionFlag,
	SendAlwaysFlag,
	ValueLengthCheckFlag,
	CheckTransferFlag,
	DCDTNFTImprovementV1Flag,
	FixOldTokenLiquidityFlag,
	WipeSingleNFTLiquidityDecreaseFlag,
	AlwaysSaveTokenMetaDataFlag,
	SetGuardianFlag,
	ConsistentTokensValuesLengthCheckFlag,
	ChangeUsernameFlag,
	AutoBalanceDataTriesFlag,
	ScToScLogEventFlag,
	FixGasRemainingForSaveKeyValueFlag,
	IsChangeOwnerAddressCrossShardThroughSCFlag,
	MigrateDataTrieFlag,
	DynamicDcdtFlag,
	REWAInDCDTMultiTransferFlag,
	FixCorrectSmallIntAndGasLimitsFlag,
	FixRawHooksCopyGasLimitsFlag,
}
