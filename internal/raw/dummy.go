// SPDX-FileCopyrightText: Contributors to the IronCore project
// SPDX-License-Identifier: Apache-2.0

package raw

type Dummy struct {
}

func (Dummy) Create(_ string, _ ...CreateOption) error {
	return nil
}
