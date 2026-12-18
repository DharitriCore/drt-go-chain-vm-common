package parsers

import (
	"bytes"
	"math/big"
	"testing"

	"github.com/DharitriCore/drt-go-chain-core/core"
	vmcommon "github.com/DharitriCore/drt-go-chain-vm-common"
	"github.com/DharitriCore/drt-go-chain-vm-common/mock"
	"github.com/stretchr/testify/require"
)

func TestDcdtTransferParser_ParseMultiNFTTransferRejectsOverflowCount(t *testing.T) {
	t.Parallel()

	dcdtParser, _ := NewDCDTTransferParser(&mock.MarshalizerMock{})
	overflowCount := []byte{1, 0, 0, 0, 0, 0, 0, 0, 0}
	receiver := bytes.Repeat([]byte{2}, 32)

	testCases := []struct {
		name string
		args [][]byte
	}{
		{
			name: "count first",
			args: [][]byte{overflowCount, []byte("tokenID"), []byte{1}, []byte{1}},
		},
		{
			name: "receiver first",
			args: [][]byte{receiver, overflowCount, []byte("tokenID"), []byte{1}, []byte{1}},
		},
	}

	for _, testCase := range testCases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			parsedData, err := dcdtParser.ParseDCDTTransfers(
				nil,
				receiver,
				core.BuiltInFunctionMultiDCDTNFTTransfer,
				testCase.args,
			)

			require.Nil(t, parsedData)
			require.Equal(t, ErrTooManyTransfers, err)
		})
	}
}

func TestDcdtTransferParser_ParseMultiNFTTransferRejectsCountAboveLimitBeforeArgumentLengthValidation(t *testing.T) {
	t.Parallel()

	dcdtParser, _ := NewDCDTTransferParser(&mock.MarshalizerMock{})
	aboveLimitCount := big.NewInt(MaxNumberOfTransferInMultiTransfer + 1).Bytes()
	receiver := bytes.Repeat([]byte{2}, 32)

	testCases := []struct {
		name string
		args [][]byte
	}{
		{
			name: "count first",
			args: [][]byte{aboveLimitCount, []byte("tokenID"), []byte{1}, []byte{1}},
		},
		{
			name: "receiver first",
			args: [][]byte{receiver, aboveLimitCount, []byte("tokenID"), []byte{1}, []byte{1}},
		},
	}

	for _, testCase := range testCases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			parsedData, err := dcdtParser.ParseDCDTTransfers(
				nil,
				receiver,
				core.BuiltInFunctionMultiDCDTNFTTransfer,
				testCase.args,
			)

			require.Nil(t, parsedData)
			require.Equal(t, ErrTooManyTransfers, err)
		})
	}
}

func TestDcdtTransferParser_ParseMultiNFTTransferRejectsZeroCount(t *testing.T) {
	t.Parallel()

	dcdtParser, _ := NewDCDTTransferParser(&mock.MarshalizerMock{})
	receiver := bytes.Repeat([]byte{2}, 32)

	testCases := []struct {
		name string
		args [][]byte
	}{
		{
			name: "count first",
			args: [][]byte{nil, []byte("tokenID"), []byte{1}, []byte{1}},
		},
		{
			name: "receiver first",
			args: [][]byte{receiver, nil, []byte("tokenID"), []byte{1}, []byte{1}},
		},
	}

	for _, testCase := range testCases {
		testCase := testCase
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			parsedData, err := dcdtParser.ParseDCDTTransfers(
				nil,
				receiver,
				core.BuiltInFunctionMultiDCDTNFTTransfer,
				testCase.args,
			)

			require.Nil(t, parsedData)
			require.Equal(t, ErrNotEnoughArguments, err)
		})
	}
}

func TestDcdtTransferParser_ParseMultiNFTTransferSenderLegWithUint64DestAddress(t *testing.T) {
	t.Parallel()

	sender := bytes.Repeat([]byte{0x11}, 32)
	uint64Dest := make([]byte, 32)
	uint64Dest[31] = 1

	parserOn, err := NewDCDTTransferParserWithEnableEpochs(&mock.MarshalizerMock{}, &mock.EnableEpochsHandlerStub{
		IsFlagEnabledCalled: func(flag core.EnableEpochFlag) bool {
			return flag == vmcommon.FixRawHooksCopyGasLimitsFlag
		},
	})
	require.NoError(t, err)

	parsedData, err := parserOn.ParseDCDTTransfers(
		sender,
		sender,
		core.BuiltInFunctionMultiDCDTNFTTransfer,
		[][]byte{uint64Dest, {1}, []byte("TOK-abcdef"), {0}, {5}, []byte("endpoint")},
	)
	require.NoError(t, err)
	require.Equal(t, uint64Dest, parsedData.RcvAddr)
	require.Len(t, parsedData.DCDTTransfers, 1)
	require.Equal(t, uint64(5), parsedData.DCDTTransfers[0].DCDTValue.Uint64())
	require.Equal(t, "endpoint", parsedData.CallFunction)

	invalidLenCases := [][]byte{
		{1},
		bytes.Repeat([]byte{1}, len(sender)-1),
		bytes.Repeat([]byte{1}, len(sender)+1),
	}
	for _, badDest := range invalidLenCases {
		parsedBad, errBad := parserOn.ParseDCDTTransfers(
			sender,
			sender,
			core.BuiltInFunctionMultiDCDTNFTTransfer,
			[][]byte{badDest, {1}, []byte("TOK-abcdef"), {0}, {5}},
		)
		require.Nil(t, parsedBad)
		require.Equal(t, ErrNotEnoughArguments, errBad)
	}

	// Cross-address (sndAddr != rcvAddr) under flag accepts intra-shard OutputTransfer when args[0] == rcvAddr
	// (including uint64-shaped smart contract addresses), while rejecting arbitrary non-matching 32-byte args[0].
	parsedIntra, errIntra := parserOn.ParseDCDTTransfers(
		sender,
		uint64Dest,
		core.BuiltInFunctionMultiDCDTNFTTransfer,
		[][]byte{uint64Dest, {1}, []byte("TOK-abcdef"), {0}, {5}, []byte("endpoint")},
	)
	require.NoError(t, errIntra)
	require.Equal(t, uint64Dest, parsedIntra.RcvAddr)
	require.Len(t, parsedIntra.DCDTTransfers, 1)
	require.Equal(t, uint64(5), parsedIntra.DCDTTransfers[0].DCDTValue.Uint64())

	other := bytes.Repeat([]byte{0x22}, 32)
	bigNonUint64 := bytes.Repeat([]byte{0x33}, 32)
	_, errCrossOn := parserOn.ParseDCDTTransfers(
		sender,
		other,
		core.BuiltInFunctionMultiDCDTNFTTransfer,
		[][]byte{bigNonUint64, {1}, []byte("TOK-abcdef"), {0}, {5}, []byte("endpoint")},
	)
	require.Equal(t, ErrTooManyTransfers, errCrossOn)

	// Flag OFF retains legacy fallback behavior
	parserOff, err := NewDCDTTransferParserWithEnableEpochs(&mock.MarshalizerMock{}, &mock.EnableEpochsHandlerStub{
		IsFlagEnabledCalled: func(_ core.EnableEpochFlag) bool {
			return false
		},
	})
	require.NoError(t, err)
	parsedOff, errOff := parserOff.ParseDCDTTransfers(
		sender,
		other,
		core.BuiltInFunctionMultiDCDTNFTTransfer,
		[][]byte{bigNonUint64, {1}, []byte("TOK-abcdef"), {0}, {5}},
	)
	require.NoError(t, errOff)
	require.Equal(t, bigNonUint64, parsedOff.RcvAddr)

	// Constructor nil checks
	_, errNilMar := NewDCDTTransferParserWithEnableEpochs(nil, &mock.EnableEpochsHandlerStub{})
	require.Equal(t, ErrNilMarshalizer, errNilMar)
	_, errNilEpochs := NewDCDTTransferParserWithEnableEpochs(&mock.MarshalizerMock{}, nil)
	require.Equal(t, ErrNilEnableEpochsHandler, errNilEpochs)
}
