package builtInFunctions

import (
	"testing"

	"github.com/DharitriCore/drt-go-chain-core/core"
	"github.com/DharitriCore/drt-go-chain-core/data/dcdt"
	"github.com/DharitriCore/drt-go-chain-vm-common/mock"
	"github.com/stretchr/testify/require"
)

// Ordinary in-memory metadata reconciliation for existing complete version
// records. No token transfer, contract call, account or storage access occurs.
func TestQualSP218Z4Common65fOrdinaryMetadataReadback(t *testing.T) {
	m := &mock.MarshalizerMock{}
	currentVersion := &dcdt.MetaDataVersion{Name: 4, Hash: 4, URIs: 4}
	incomingVersion := &dcdt.MetaDataVersion{Name: 2, Hash: 2, URIs: 2}
	currentBytes, err := m.Marshal(currentVersion)
	require.NoError(t, err)
	incomingBytes, err := m.Marshal(incomingVersion)
	require.NoError(t, err)

	current := &dcdt.DCDigitalToken{
		Reserved: currentBytes,
		TokenMetaData: &dcdt.MetaData{
			Name: []byte("current label"), Hash: []byte("current digest label"), URIs: [][]byte{[]byte("current location label")},
		},
	}
	incoming := &dcdt.DCDigitalToken{
		Reserved: incomingBytes,
		TokenMetaData: &dcdt.MetaData{
			Name: []byte("earlier label"), Hash: []byte("earlier digest label"), URIs: [][]byte{[]byte("earlier location label")},
		},
	}
	flags := &mock.EnableEpochsHandlerStub{IsFlagEnabledCalled: func(flag core.EnableEpochFlag) bool {
		return flag == DynamicDcdtFlag
	}}
	result, err := getLatestMetaData(current, incoming, flags, m)
	require.NoError(t, err)
	require.Equal(t, []byte("current label"), result.TokenMetaData.Name)
	require.Equal(t, []byte("current digest label"), result.TokenMetaData.Hash)
	require.Equal(t, [][]byte{[]byte("current location label")}, result.TokenMetaData.URIs)
	var version dcdt.MetaDataVersion
	require.NoError(t, m.Unmarshal(&version, result.Reserved))
	require.Equal(t, *currentVersion, version)
}
