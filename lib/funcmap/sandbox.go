/*
Copyright 2026. projectsveltos.io. All rights reserved.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package funcmap

import (
	"text/template"
)

// hostFunctions are the sprig functions that reach the host the template is
// rendered on: env and expandenv read the process environment, getHostByName
// performs a DNS lookup. They are removed from a sandboxed function map.
// The other non hermetic sprig functions (now, date, uuidv4, rand*) only
// produce values and stay available.
var (
	hostFunctions = []string{"env", "expandenv", "getHostByName"}
)

// SveltosSandboxedFuncMap returns the same function map as SveltosFuncMap
// without the functions that reach the host (env, expandenv, getHostByName).
// It must be used to render templates that are not fully trusted.
func SveltosSandboxedFuncMap(useTextTemplate bool) template.FuncMap {
	funcMap := SveltosFuncMap(useTextTemplate)

	for _, name := range hostFunctions {
		delete(funcMap, name)
	}

	return funcMap
}
