// Copyright (C) 2023 Percona LLC
//
// This program is free software: you can redistribute it and/or modify
// it under the terms of the GNU Affero General Public License as published by
// the Free Software Foundation, either version 3 of the License, or
// (at your option) any later version.
//
// This program is distributed in the hope that it will be useful,
// but WITHOUT ANY WARRANTY; without even the implied warranty of
// MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
// GNU Affero General Public License for more details.
//
// You should have received a copy of the GNU Affero General Public License
// along with this program. If not, see <https://www.gnu.org/licenses/>.

package models

//go:generate go tool reform

// OmStorageKeyID is the access key id of a typed storage key that PMM sent to a host, by the id PMM gave the key; it outlives the key.
//
//reform:om_storage_key_ids
type OmStorageKeyID struct {
	KeyRef      string               `reform:"key_ref,pk"`
	AccessKeyID OmStorageAccessKeyID `reform:"access_key_id"`
}
