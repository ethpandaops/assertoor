package tasks

import (
	"github.com/ethpandaops/assertoor/pkg/types"

	checkclientsarehealthy "github.com/ethpandaops/assertoor/pkg/tasks/check_clients_are_healthy"
	checkconsensusapi "github.com/ethpandaops/assertoor/pkg/tasks/check_consensus_api"
	checkconsensusattestationstats "github.com/ethpandaops/assertoor/pkg/tasks/check_consensus_attestation_stats"
	checkconsensusblobcount "github.com/ethpandaops/assertoor/pkg/tasks/check_consensus_blob_count"
	checkconsensusblockproposals "github.com/ethpandaops/assertoor/pkg/tasks/check_consensus_block_proposals"
	checkconsensusbuildersstatus "github.com/ethpandaops/assertoor/pkg/tasks/check_consensus_builder_status"
	checkconsensusfinality "github.com/ethpandaops/assertoor/pkg/tasks/check_consensus_finality"
	checkconsensusforks "github.com/ethpandaops/assertoor/pkg/tasks/check_consensus_forks"
	checkconsensusidentity "github.com/ethpandaops/assertoor/pkg/tasks/check_consensus_identity"
	checkconsensusproposerduty "github.com/ethpandaops/assertoor/pkg/tasks/check_consensus_proposer_duty"
	checkconsensusreorgs "github.com/ethpandaops/assertoor/pkg/tasks/check_consensus_reorgs"
	checkconsensusslotrange "github.com/ethpandaops/assertoor/pkg/tasks/check_consensus_slot_range"
	checkconsensussyncstatus "github.com/ethpandaops/assertoor/pkg/tasks/check_consensus_sync_status"
	checkconsensusvalidatorstatus "github.com/ethpandaops/assertoor/pkg/tasks/check_consensus_validator_status"
	checkethcall "github.com/ethpandaops/assertoor/pkg/tasks/check_eth_call"
	checkethconfig "github.com/ethpandaops/assertoor/pkg/tasks/check_eth_config"
	checkexecutionsyncstatus "github.com/ethpandaops/assertoor/pkg/tasks/check_execution_sync_status"
	checkhttpjson "github.com/ethpandaops/assertoor/pkg/tasks/check_http_json"
	checkhttpmetrics "github.com/ethpandaops/assertoor/pkg/tasks/check_http_metrics"
	generateattestations "github.com/ethpandaops/assertoor/pkg/tasks/generate_attestations"
	generatebatchdeposits "github.com/ethpandaops/assertoor/pkg/tasks/generate_batch_deposits"
	generateblobtransactions "github.com/ethpandaops/assertoor/pkg/tasks/generate_blob_transactions"
	generateblschanges "github.com/ethpandaops/assertoor/pkg/tasks/generate_bls_changes"
	generatebuilderdeposits "github.com/ethpandaops/assertoor/pkg/tasks/generate_builder_deposits"
	generatebuilderexits "github.com/ethpandaops/assertoor/pkg/tasks/generate_builder_exits"
	generatechildwallet "github.com/ethpandaops/assertoor/pkg/tasks/generate_child_wallet"
	generateconsolidations "github.com/ethpandaops/assertoor/pkg/tasks/generate_consolidations"
	generatedeposits "github.com/ethpandaops/assertoor/pkg/tasks/generate_deposits"
	generateeoatransactions "github.com/ethpandaops/assertoor/pkg/tasks/generate_eoa_transactions"
	generateexits "github.com/ethpandaops/assertoor/pkg/tasks/generate_exits"
	generateslashings "github.com/ethpandaops/assertoor/pkg/tasks/generate_slashings"
	generatetransaction "github.com/ethpandaops/assertoor/pkg/tasks/generate_transaction"
	generatewithdrawalrequests "github.com/ethpandaops/assertoor/pkg/tasks/generate_withdrawal_requests"
	getconsensusblockheader "github.com/ethpandaops/assertoor/pkg/tasks/get_consensus_block_header"
	getconsensusproposerduties "github.com/ethpandaops/assertoor/pkg/tasks/get_consensus_proposer_duties"
	getconsensusspecs "github.com/ethpandaops/assertoor/pkg/tasks/get_consensus_specs"
	getconsensusvalidators "github.com/ethpandaops/assertoor/pkg/tasks/get_consensus_validators"
	checkexecutionblock "github.com/ethpandaops/assertoor/pkg/tasks/get_execution_block"
	getpubkeysfrommnemonic "github.com/ethpandaops/assertoor/pkg/tasks/get_pubkeys_from_mnemonic"
	getrandommnemonic "github.com/ethpandaops/assertoor/pkg/tasks/get_random_mnemonic"
	getwalletdetails "github.com/ethpandaops/assertoor/pkg/tasks/get_wallet_details"
	runcommand "github.com/ethpandaops/assertoor/pkg/tasks/run_command"
	runexternaltasks "github.com/ethpandaops/assertoor/pkg/tasks/run_external_tasks"
	runjavascript "github.com/ethpandaops/assertoor/pkg/tasks/run_javascript"
	runnetworkdisruption "github.com/ethpandaops/assertoor/pkg/tasks/run_network_disruption"
	runshell "github.com/ethpandaops/assertoor/pkg/tasks/run_shell"
	runspamoorscenario "github.com/ethpandaops/assertoor/pkg/tasks/run_spamoor_scenario"
	runtaskbackground "github.com/ethpandaops/assertoor/pkg/tasks/run_task_background"
	runtaskmatrix "github.com/ethpandaops/assertoor/pkg/tasks/run_task_matrix"
	runtaskoptions "github.com/ethpandaops/assertoor/pkg/tasks/run_task_options"
	runtasks "github.com/ethpandaops/assertoor/pkg/tasks/run_tasks"
	runtasksconcurrent "github.com/ethpandaops/assertoor/pkg/tasks/run_tasks_concurrent"
	sleep "github.com/ethpandaops/assertoor/pkg/tasks/sleep"
	tysmhookactivation "github.com/ethpandaops/assertoor/pkg/tasks/tysm_hook_activation"
	tysmhookdeactivation "github.com/ethpandaops/assertoor/pkg/tasks/tysm_hook_deactivation"
)

var AvailableTaskDescriptors = []*types.TaskDescriptor{
	checkclientsarehealthy.TaskDescriptor,
	checkconsensusapi.TaskDescriptor,
	checkconsensusattestationstats.TaskDescriptor,
	checkconsensusblobcount.TaskDescriptor,
	checkconsensusblockproposals.TaskDescriptor,
	checkconsensusbuildersstatus.TaskDescriptor,
	checkconsensusfinality.TaskDescriptor,
	checkconsensusforks.TaskDescriptor,
	checkconsensusidentity.TaskDescriptor,
	checkconsensusproposerduty.TaskDescriptor,
	checkconsensusreorgs.TaskDescriptor,
	checkconsensusslotrange.TaskDescriptor,
	checkconsensussyncstatus.TaskDescriptor,
	checkconsensusvalidatorstatus.TaskDescriptor,
	checkexecutionblock.TaskDescriptor,
	checkethcall.TaskDescriptor,
	checkethconfig.TaskDescriptor,
	checkhttpjson.TaskDescriptor,
	checkhttpmetrics.TaskDescriptor,
	checkexecutionsyncstatus.TaskDescriptor,
	generateattestations.TaskDescriptor,
	generatebatchdeposits.TaskDescriptor,
	generateblobtransactions.TaskDescriptor,
	generateblschanges.TaskDescriptor,
	generatechildwallet.TaskDescriptor,
	generateconsolidations.TaskDescriptor,
	generatebuilderdeposits.TaskDescriptor,
	generatebuilderexits.TaskDescriptor,
	generateeoatransactions.TaskDescriptor,
	generatedeposits.TaskDescriptor,
	generateexits.TaskDescriptor,
	generateslashings.TaskDescriptor,
	generatetransaction.TaskDescriptor,
	generatewithdrawalrequests.TaskDescriptor,
	getconsensusblockheader.TaskDescriptor,
	getconsensusproposerduties.TaskDescriptor,
	getconsensusspecs.TaskDescriptor,
	getconsensusvalidators.TaskDescriptor,
	getpubkeysfrommnemonic.TaskDescriptor,
	getrandommnemonic.TaskDescriptor,
	getwalletdetails.TaskDescriptor,
	runcommand.TaskDescriptor,
	runexternaltasks.TaskDescriptor,
	runjavascript.TaskDescriptor,
	runnetworkdisruption.TaskDescriptor,
	runshell.TaskDescriptor,
	runspamoorscenario.TaskDescriptor,
	runtaskbackground.TaskDescriptor,
	runtaskmatrix.TaskDescriptor,
	runtaskoptions.TaskDescriptor,
	runtasks.TaskDescriptor,
	runtasksconcurrent.TaskDescriptor,
	sleep.TaskDescriptor,
	tysmhookactivation.TaskDescriptor,
	tysmhookdeactivation.TaskDescriptor,
}

func GetTaskDescriptor(name string) *types.TaskDescriptor {
	// lookup task descriptor by name
	var taskDescriptor *types.TaskDescriptor

	for _, taskDesc := range AvailableTaskDescriptors {
		if taskDesc.Name == name {
			taskDescriptor = taskDesc
			break
		}

		if len(taskDesc.Aliases) > 0 {
			isAlias := false

			for _, alias := range taskDesc.Aliases {
				if alias == name {
					isAlias = true
					break
				}
			}

			if isAlias {
				taskDescriptor = taskDesc
				break
			}
		}
	}

	return taskDescriptor
}
