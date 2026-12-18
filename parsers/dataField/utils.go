package datafield

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"math/big"
	"unicode"

	"github.com/DharitriCore/drt-go-chain-core/core"
)

const (
	dcdtIdentifierSeparator  = "-"
	dcdtRandomSequenceLength = 6
)

// TODO refactor this part to use the built-in container for the list of all the built-in functions
func getAllBuiltInFunctions() []string {
	return []string{
		core.BuiltInFunctionClaimDeveloperRewards,
		core.BuiltInFunctionChangeOwnerAddress,
		core.BuiltInFunctionSetUserName,
		core.BuiltInFunctionSaveKeyValue,
		core.BuiltInFunctionDCDTTransfer,
		core.BuiltInFunctionDCDTBurn,
		core.BuiltInFunctionDCDTFreeze,
		core.BuiltInFunctionDCDTUnFreeze,
		core.BuiltInFunctionDCDTWipe,
		core.BuiltInFunctionDCDTPause,
		core.BuiltInFunctionDCDTUnPause,
		core.BuiltInFunctionSetDCDTRole,
		core.BuiltInFunctionUnSetDCDTRole,
		core.BuiltInFunctionDCDTSetLimitedTransfer,
		core.BuiltInFunctionDCDTUnSetLimitedTransfer,
		core.BuiltInFunctionDCDTLocalMint,
		core.BuiltInFunctionDCDTLocalBurn,
		core.BuiltInFunctionDCDTNFTTransfer,
		core.BuiltInFunctionDCDTNFTCreate,
		core.BuiltInFunctionDCDTNFTAddQuantity,
		core.BuiltInFunctionDCDTNFTCreateRoleTransfer,
		core.BuiltInFunctionDCDTNFTBurn,
		core.BuiltInFunctionDCDTNFTAddURI,
		core.BuiltInFunctionDCDTNFTUpdateAttributes,
		core.BuiltInFunctionMultiDCDTNFTTransfer,
		core.BuiltInFunctionMigrateDataTrie,
		core.DCDTRoleLocalMint,
		core.DCDTRoleLocalBurn,
		core.DCDTRoleNFTCreate,
		core.DCDTRoleNFTCreateMultiShard,
		core.DCDTRoleNFTAddQuantity,
		core.DCDTRoleNFTBurn,
		core.DCDTRoleNFTAddURI,
		core.DCDTRoleNFTUpdateAttributes,
		core.DCDTRoleTransfer,
		core.BuiltInFunctionSetGuardian,
		core.BuiltInFunctionUnGuardAccount,
		core.BuiltInFunctionGuardAccount,
		core.DCDTMetaDataRecreate,
		core.DCDTMetaDataUpdate,
		core.DCDTSetNewURIs,
		core.DCDTModifyCreator,
		core.DCDTModifyRoyalties,
		core.DCDTSetTokenType,
	}
}

func isBuiltInFunction(builtInFunctionsList []string, function string) bool {
	for _, builtInFunction := range builtInFunctionsList {
		if builtInFunction == function {
			return true
		}
	}

	return false
}

func computeTokenIdentifier(token string, nonce uint64) string {
	if token == "" || nonce == 0 {
		return ""
	}

	nonceBig := big.NewInt(0).SetUint64(nonce)
	hexEncodedNonce := hex.EncodeToString(nonceBig.Bytes())
	return fmt.Sprintf("%s-%s", token, hexEncodedNonce)
}

func extractTokenAndNonce(arg []byte) (string, uint64) {
	firstDash := bytes.IndexByte(arg, dcdtIdentifierSeparator[0])
	if firstDash < 0 {
		return string(arg), 0
	}

	identifierEnd := firstDash + 1 + dcdtRandomSequenceLength
	if len(arg) <= identifierEnd {
		return string(arg), 0
	}

	identifier := string(arg[:identifierEnd])
	nonce := big.NewInt(0).SetBytes(arg[identifierEnd:])

	return identifier, nonce.Uint64()
}

func isEmptyAddr(addrLength int, address []byte) bool {
	emptyAddr := make([]byte, addrLength)

	return bytes.Equal(address, emptyAddr)
}

func isASCIIString(input string) bool {
	for i := 0; i < len(input); i++ {
		if input[i] > unicode.MaxASCII {
			return false
		}
	}

	return true
}
