// Unit tests for the autoprovision group gate (boom-93f.1.6) — pure logic, no
// issuer and no DB, mirroring oidc_role_test.go.
//
// The gate exists because autoprovision is otherwise all-or-nothing while the
// Authentik application is bound to a SHARED group (talos-apps, bound to a
// dozen homelab apps). Reaching the callback therefore proves only that the IdP
// let you at boomtime — not that boomtime should enroll you. These assert the
// two properties that make the gate trustworthy: it is inert when unconfigured,
// and it is an intersection (not a role lookup) when configured.
package auth

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("OIDCResolver.mayProvision", func() {
	// Built directly rather than via NewOIDCResolver so these stay issuer-free.
	gated := func(allow ...string) *OIDCResolver {
		return &OIDCResolver{provisionGroups: newStringSet(allow)}
	}

	Describe("with NO allowlist configured (the default)", func() {
		It("allows any identity — byte-identical to before the gate existed", func() {
			r := gated()
			Expect(r.mayProvision([]string{"talos-apps"})).To(BeTrue())
			Expect(r.mayProvision([]string{"anything", "at", "all"})).To(BeTrue())
			Expect(r.mayProvision(nil)).To(BeTrue())
			Expect(r.mayProvision([]string{})).To(BeTrue())
		})

		It("treats an empty slice the same as nil (parseCSVList returns nil for blank)", func() {
			Expect(gated().provisionGroups).To(BeNil())
			Expect((&OIDCResolver{provisionGroups: newStringSet([]string{})}).provisionGroups).To(BeNil())
		})
	})

	Describe("with an allowlist configured", func() {
		It("allows an identity carrying the allowed group", func() {
			Expect(gated("boomtime-users").mayProvision([]string{"boomtime-users"})).To(BeTrue())
		})

		It("REFUSES the shared application group that merely grants access", func() {
			// The whole point: talos-apps gets you to the callback, and must
			// NOT get you an account.
			Expect(gated("boomtime-users").mayProvision([]string{"talos-apps"})).To(BeFalse())
			Expect(gated("boomtime-users").mayProvision([]string{"talos-apps", "cluster-admin"})).To(BeFalse())
		})

		It("REFUSES an identity with no groups at all", func() {
			// Contrast with RoleFromGroups, which fails OPEN to RoleLight here.
			// A role default is fine; an enrollment default is not.
			Expect(gated("boomtime-users").mayProvision(nil)).To(BeFalse())
			Expect(gated("boomtime-users").mayProvision([]string{})).To(BeFalse())
		})

		It("allows on ANY intersection, not just a sole membership", func() {
			r := gated("boomtime-users")
			Expect(r.mayProvision([]string{"talos-apps", "boomtime-users"})).To(BeTrue())
			Expect(r.mayProvision([]string{"boomtime-users", "talos-apps"})).To(BeTrue())
		})

		It("accepts several allowed groups", func() {
			r := gated("boomtime-users", "boomtime-staff")
			Expect(r.mayProvision([]string{"boomtime-staff"})).To(BeTrue())
			Expect(r.mayProvision([]string{"boomtime-users"})).To(BeTrue())
			Expect(r.mayProvision([]string{"talos-apps"})).To(BeFalse())
		})

		It("is INDEPENDENT of the role map — a role-granting group does not grant enrollment", func() {
			// boomtime-admin names a tier; it is not the self-enrollment group.
			// Conflating the two would make every tier group an enrollment
			// grant, which is not expressible as a silo.
			r := gated("boomtime-users")
			Expect(r.mayProvision([]string{"boomtime-admin"})).To(BeFalse())
			Expect(r.mayProvision([]string{"boomtime-full"})).To(BeFalse())
			Expect(r.mayProvision([]string{"boomtime-light"})).To(BeFalse())
		})

		It("matches group names exactly (no case-folding, no prefix match)", func() {
			r := gated("boomtime-users")
			Expect(r.mayProvision([]string{"Boomtime-Users"})).To(BeFalse())
			Expect(r.mayProvision([]string{"boomtime-users-readonly"})).To(BeFalse())
			Expect(r.mayProvision([]string{"boomtime"})).To(BeFalse())
		})
	})
})
