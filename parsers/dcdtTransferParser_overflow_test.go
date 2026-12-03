package parsers

import (
	"bytes"
	"math/big"
	"testing"

	"github.com/DharitriCore/drt-go-chain-core/core"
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
