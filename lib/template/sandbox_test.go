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

package template_test

import (
	"bytes"
	"strings"
	"text/template"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	libsveltostemplate "github.com/projectsveltos/libsveltos/lib/template"
)

const testEnvVar = "SVELTOS_TEMPLATE_SANDBOX_TEST"

var hostFunctionNames = strings.Fields("env expandenv getHostByName")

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

var _ = Describe("SandboxedExtraFuncMap", func() {
	It("does not contain the functions that reach the host", func() {
		funcMap := libsveltostemplate.SandboxedExtraFuncMap()
		for _, name := range hostFunctionNames {
			Expect(funcMap).ToNot(HaveKey(name), name)
		}
	})

	It("cannot read the environment", func() {
		GinkgoT().Setenv(testEnvVar, "secret")

		// ExtraFuncMap still exposes env
		out, err := render(libsveltostemplate.ExtraFuncMap(), `{{ env "`+testEnvVar+`" }}`)
		Expect(err).To(BeNil())
		Expect(out).To(Equal("secret"))

		for _, text := range []string{
			`{{ env "` + testEnvVar + `" }}`,
			`{{ expandenv "$` + testEnvVar + `" }}`,
		} {
			_, err = render(libsveltostemplate.SandboxedExtraFuncMap(), text)
			Expect(err).ToNot(BeNil(), text)
		}
	})

	It("cannot resolve host names", func() {
		_, err := render(libsveltostemplate.SandboxedExtraFuncMap(), `{{ getHostByName "localhost" }}`)
		Expect(err).ToNot(BeNil())
	})

	It("keeps the other sprig functions and the Sveltos functions", func() {
		funcMap := libsveltostemplate.SandboxedExtraFuncMap()
		for _, name := range []string{
			"now", "date", "uuidv4", "randAlphaNum", "upper", "b64enc",
		} {
			Expect(funcMap).To(HaveKey(name), name)
		}

		out, err := render(funcMap, `{{ "a" | upper }}{{ len (uuidv4) }}`)
		Expect(err).To(BeNil())
		Expect(out).To(Equal("A36"))
	})

	It("does not alter the map returned by ExtraFuncMap", func() {
		_ = libsveltostemplate.SandboxedExtraFuncMap()
		funcMap := libsveltostemplate.ExtraFuncMap()
		for _, name := range hostFunctionNames {
			Expect(funcMap).To(HaveKey(name), name)
		}
	})
})
