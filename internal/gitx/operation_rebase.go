package gitx

import (
	"errors"
	"os"
	"strings"
)

func readRebaseDetails(root *os.Root, dir string) (Operation, string, error) {
	op := Operation{Kind: OpRebase}
	if dir == "rebase-merge" {
		var err error
		op.Interactive, err = operationMarker(root, dir+"/interactive")
		if err != nil {
			return op, "", err
		}
		if op.Interactive {
			op.Stopped, err = rebaseEditStop(root)
			if err != nil {
				return op, "", err
			}
		}
	}
	return readRebaseProgress(root, dir, op)
}

func readRebaseProgress(root *os.Root, dir string, op Operation) (Operation, string, error) {
	stepFile, totalFile, commitFile := "next", "last", "original-commit"
	if dir == "rebase-merge" {
		stepFile, totalFile, commitFile = "msgnum", "end", "stopped-sha"
	}
	head, headErr := readOperationFile(root, dir+"/head-name")
	onto, ontoErr := readOperationFile(root, dir+"/onto")
	step, stepErr := readOperationFile(root, dir+"/"+stepFile)
	total, totalErr := readOperationFile(root, dir+"/"+totalFile)
	commit, commitErr := readOperationFile(root, dir+"/"+commitFile)
	if err := errors.Join(headErr, ontoErr, stepErr, totalErr, commitErr); err != nil {
		return op, "", err
	}
	if commit == "" {
		commit, commitErr = readOperationFile(root, "REBASE_HEAD")
	}
	op.Head, _ = strings.CutPrefix(strings.TrimSpace(head), localBranchPrefix)
	if op.Head == "detached HEAD" {
		op.Head = ""
	}
	op.Onto = strings.TrimSpace(onto)
	op.Step, stepErr = operationCount(step)
	op.Total, totalErr = operationCount(total)
	return op, commit, errors.Join(commitErr, stepErr, totalErr)
}

func rebaseEditStop(root *os.Root) (bool, error) {
	amend, err := operationMarker(root, "rebase-merge/amend")
	if err != nil || !amend {
		return false, err
	}
	done, err := readOperationFile(root, "rebase-merge/done")
	done = strings.TrimSpace(done)
	last := done[strings.LastIndexByte(done, '\n')+1:]
	fields := strings.Fields(last)
	return len(fields) > 0 && (fields[0] == "edit" || fields[0] == "e"), err
}
