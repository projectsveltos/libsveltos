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

package funcmap_test

import (
	"bytes"
	"text/template"

	"github.com/Masterminds/sprig/v3"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"github.com/projectsveltos/libsveltos/lib/funcmap"
)

const testEnvVar = "SVELTOS_FUNCMAP_SANDBOX_TEST"

var hostFunctionNames = []string{"env", "expandenv", "getHostByName"}

func render(funcMap template.FuncMap, text string) (string, error) {
	tmpl, err := template.New("test").Funcs(funcMap).Parse(text)
	if err != nil {
		return "", err
	}

	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, nil); err != nil {
		return "", err
	}

	return buf.String(), nil
}

var _ = Describe("SveltosSandboxedFuncMap", func() {
	It("does not contain the functions that reach the host", func() {
		for _, useTextTemplate := range []bool{true, false} {
			funcMap := funcmap.SveltosSandboxedFuncMap(useTextTemplate)
			for _, name := range hostFunctionNames {
				Expect(funcMap).ToNot(HaveKey(name), name)
			}
		}
	})

	It("cannot read the environment", func() {
		GinkgoT().Setenv(testEnvVar, "secret")

		// sprig itself still exposes env
		out, err := render(sprig.TxtFuncMap(), `{{ env "`+testEnvVar+`" }}`)
		Expect(err).To(BeNil())
		Expect(out).To(Equal("secret"))

		for _, text := range []string{
			`{{ env "` + testEnvVar + `" }}`,
			`{{ expandenv "$` + testEnvVar + `" }}`,
		} {
			_, err = render(funcmap.SveltosSandboxedFuncMap(true), text)
			Expect(err).ToNot(BeNil(), text)
		}
	})

	It("cannot resolve host names", func() {
		_, err := render(funcmap.SveltosSandboxedFuncMap(true), `{{ getHostByName "localhost" }}`)
		Expect(err).ToNot(BeNil())
	})

	It("keeps the other sprig functions and the Sveltos functions", func() {
		for _, useTextTemplate := range []bool{true, false} {
			funcMap := funcmap.SveltosSandboxedFuncMap(useTextTemplate)
			for _, name := range []string{
				"now", "date", "uuidv4", "randAlphaNum", "upper", "b64enc",
				"toYaml", "fromYaml", "toJson", "toToml",
			} {
				Expect(funcMap).To(HaveKey(name), name)
			}
		}

		out, err := render(funcmap.SveltosSandboxedFuncMap(true), `{{ "a" | upper }}{{ len (uuidv4) }}`)
		Expect(err).To(BeNil())
		Expect(out).To(Equal("A36"))
	})

	It("does not alter the sprig function map", func() {
		_ = funcmap.SveltosSandboxedFuncMap(true)
		funcMap := sprig.TxtFuncMap()
		for _, name := range hostFunctionNames {
			Expect(funcMap).To(HaveKey(name), name)
		}
	})
})
