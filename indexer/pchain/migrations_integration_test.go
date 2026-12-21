//go:build integration
// +build integration

package pchain

import (
	"flare-indexer/database"
	"testing"

	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// One output row for each owner of an output, as the batch indexer writes them
func outputRows(txID string, outputType database.PChainOutputType, idx uint32, owners ...string) []*database.PChainTxOutput {
	rows := make([]*database.PChainTxOutput, len(owners))
	for i, owner := range owners {
		rows[i] = &database.PChainTxOutput{
			Type:     outputType,
			TxOutput: database.TxOutput{TxID: txID, Amount: 1000, Idx: idx, Address: owner},
		}
	}
	return rows
}

// Output indexes of the rows of a tx of the given type, in the order the rows were inserted
func outputIndexes(t *testing.T, db *gorm.DB, txID string, outputType database.PChainOutputType) []uint32 {
	var indexes []uint32
	err := db.Model(&database.PChainTxOutput{}).
		Where("tx_id = ? AND type = ?", txID, outputType).
		Order("id").
		Pluck("idx", &indexes).Error
	require.NoError(t, err)
	return indexes
}

func TestFixStakeOutputIndexes(t *testing.T) {
	db := autoRenewTestDB(t)

	const (
		tx  = database.PChainDefaultOutput
		stk = database.PChainStakeOutput
		rwd = database.PChainRewardOutput
	)
	var rows []*database.PChainTxOutput
	add := func(newRows []*database.PChainTxOutput) { rows = append(rows, newRows...) }

	// Written before the fix: one output and one stake output of three owners each, the stake output
	// numbered after the three rows of the output. Its reward UTXO has the index the chain gave it.
	add(outputRows("multiOwner", tx, 0, "a", "b", "c"))
	add(outputRows("multiOwner", stk, 3, "a", "b", "c"))
	add(outputRows("multiOwner", rwd, 2, "a"))

	// Written before the fix: outputs of one and two owners, two stake outputs
	add(outputRows("twoStakes", tx, 0, "a"))
	add(outputRows("twoStakes", tx, 1, "a", "b"))
	add(outputRows("twoStakes", stk, 3, "a", "b"))
	add(outputRows("twoStakes", stk, 4, "c"))

	// Written after the fix: the stake output follows the multi-owner output
	add(outputRows("alreadyFixed", tx, 0, "a", "b", "c"))
	add(outputRows("alreadyFixed", stk, 1, "a", "b", "c"))

	// Never affected: single-owner outputs, no outputs at all, not a staker tx
	add(outputRows("singleOwner", tx, 0, "a"))
	add(outputRows("singleOwner", tx, 1, "b"))
	add(outputRows("singleOwner", stk, 2, "a", "b"))
	add(outputRows("stakeOnly", stk, 0, "a", "b"))
	add(outputRows("notAStaker", tx, 0, "a", "b", "c"))
	add(outputRows("notAStaker", tx, 1, "a"))

	require.NoError(t, db.Create(&rows).Error)

	expected := func() {
		require.Equal(t, []uint32{0, 0, 0}, outputIndexes(t, db, "multiOwner", tx))
		require.Equal(t, []uint32{1, 1, 1}, outputIndexes(t, db, "multiOwner", stk))
		require.Equal(t, []uint32{2}, outputIndexes(t, db, "multiOwner", rwd))

		require.Equal(t, []uint32{0, 1, 1}, outputIndexes(t, db, "twoStakes", tx))
		require.Equal(t, []uint32{2, 2, 3}, outputIndexes(t, db, "twoStakes", stk))

		require.Equal(t, []uint32{0, 0, 0}, outputIndexes(t, db, "alreadyFixed", tx))
		require.Equal(t, []uint32{1, 1, 1}, outputIndexes(t, db, "alreadyFixed", stk))

		require.Equal(t, []uint32{0, 1}, outputIndexes(t, db, "singleOwner", tx))
		require.Equal(t, []uint32{2, 2}, outputIndexes(t, db, "singleOwner", stk))
		require.Equal(t, []uint32{0, 0}, outputIndexes(t, db, "stakeOnly", stk))
		require.Equal(t, []uint32{0, 0, 0, 1}, outputIndexes(t, db, "notAStaker", tx))
	}

	require.NoError(t, fixStakeOutputIndexes(db))
	expected()

	// Running it again changes nothing
	require.NoError(t, fixStakeOutputIndexes(db))
	expected()
}
