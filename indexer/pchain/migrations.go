package pchain

import (
	"flare-indexer/database"
	"flare-indexer/indexer/migrations"
	"flare-indexer/logger"
	"time"

	"gorm.io/gorm"
)

func init() {
	migrations.Container.Add("2023-02-10-00-00", "Create initial state for P-Chain transactions", createPChainTxState)
	migrations.Container.Add("2024-11-07-00-00", "Alter type column size in p_chain_txes table", alterPChainTxType)
	migrations.Container.Add("2025-09-30-00-00", "Delete all P-chain transactions", deleteTransactions)
	migrations.Container.Add("2026-02-17-00-00", "Add composite index on p_chain_txes for staking queries", addPChainTxesCompositeIndex)
	migrations.Container.Add("2026-07-28-00-00", "Add composite index on uptime_cronjobs for per-node uptime aggregation", addUptimeCronjobsCompositeIndex)
	migrations.Container.Add("2026-12-21-00-00", "Fix output index of stake outputs of staker txs with multi-owner outputs", fixStakeOutputIndexes)
}

func createPChainTxState(db *gorm.DB) error {
	return database.CreateState(db, &database.State{
		Name:           StateName,
		NextDBIndex:    0,
		LastChainIndex: 0,
		Updated:        time.Now(),
	})
}

func alterPChainTxType(db *gorm.DB) error {
	return db.Exec("ALTER TABLE p_chain_txes CHANGE COLUMN type type VARCHAR(40)").Error
}

func addPChainTxesCompositeIndex(db *gorm.DB) error {
	return db.Exec("CREATE INDEX idx_type_end_start_id ON p_chain_txes (type, end_time, start_time, id)").Error
}

// Delete all P-chain transactions and reset the state to start indexing from the beginning
func deleteTransactions(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("DELETE FROM p_chain_tx_inputs").Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM p_chain_tx_outputs").Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM p_chain_txes").Error; err != nil {
			return err
		}
		if err := tx.Exec("UPDATE states SET next_db_index = 0, last_chain_index = 0 WHERE name = ?", StateName).Error; err != nil {
			return err
		}
		return nil
	})
}

// To speed-up uptime aggregations
func addUptimeCronjobsCompositeIndex(db *gorm.DB) error {
	return db.Exec("CREATE INDEX idx_node_id_timestamp ON uptime_cronjobs (node_id, `timestamp`)").Error
}

// Stake outputs of a staker tx were numbered from the number of database rows of its outputs
// instead of from the number of its outputs, see getAddStakerTxOutputs. An output has a row for each
// of its owners, so the stake outputs of a tx with a multi-owner output were stored at too high an
// index (owner rows - outputs too high) and an input consuming one of them could not be resolved.
//
// The number of outputs of a tx is taken from the highest index of its output rows, which holds as
// long as its last output has an owner. Rows written after the fix are left alone: their first stake
// output index equals the number of outputs, not the number of output rows.
func fixStakeOutputIndexes(db *gorm.DB) error {
	result := db.Exec(`
		UPDATE p_chain_tx_outputs o
		JOIN (
			SELECT tx_id,
				SUM(type = ?) AS out_rows,
				MAX(CASE WHEN type = ? THEN idx END) + 1 AS outs,
				MIN(CASE WHEN type = ? THEN idx END) AS first_stake_idx
			FROM p_chain_tx_outputs
			GROUP BY tx_id
			HAVING out_rows > outs AND first_stake_idx = out_rows
		) t ON t.tx_id = o.tx_id
		SET o.idx = o.idx - (t.out_rows - t.outs)
		WHERE o.type = ?`,
		database.PChainDefaultOutput, database.PChainDefaultOutput, database.PChainStakeOutput, database.PChainStakeOutput,
	)
	if result.Error != nil {
		return result.Error
	}
	logger.Info("Fixed the output index of %d stake output rows", result.RowsAffected)
	return nil
}
