import { useState } from 'react';
import '../../../web/ui-kit/tokens.css';
import {
  AgencyShell,
  ClientPortalShell,
  GuestViewShell,
  IconCheck,
  IconEye,
  IconShield,
  type AgencyNavItem,
  type PortalBrandOption,
} from '../../../web/ui-kit';

type ActiveShell = 'agency' | 'portal' | 'guest';

const DEMO_BRANDS: PortalBrandOption[] = [
  { partyId: 'party-alpha', displayName: 'Northwind Dental' },
  { partyId: 'party-beta', displayName: 'Contoso Pharmacy' },
];

export default function Welcome() {
  const [activeShell, setActiveShell] = useState<ActiveShell>('agency');
  const [isPreview, setIsPreview] = useState(true);
  const [selectedBrandId, setSelectedBrandId] = useState<string>(DEMO_BRANDS[0].partyId);
  const [activeNav, setActiveNav] = useState<string>('overview');

  const activeBrand =
    DEMO_BRANDS.find((b) => b.partyId === selectedBrandId) ?? DEMO_BRANDS[0];

  const agencyNav: AgencyNavItem[] = [
    {
      id: 'overview',
      label: 'Overview',
      icon: 'dashboard',
      active: activeNav === 'overview',
      onClick: () => setActiveNav('overview'),
    },
    {
      id: 'clients',
      label: 'Clients & Brands',
      icon: 'clients',
      count: 12,
      active: activeNav === 'clients',
      onClick: () => setActiveNav('clients'),
    },
    {
      id: 'projects',
      label: 'Deliverables',
      icon: 'projects',
      count: 28,
      active: activeNav === 'projects',
      onClick: () => setActiveNav('projects'),
    },
    {
      id: 'security',
      label: 'Security & Vault',
      icon: 'security',
      active: activeNav === 'security',
      onClick: () => setActiveNav('security'),
    },
  ];

  const shellSwitcher = (
    <div
      role="tablist"
      aria-label="Core MKT official shells"
      className="fixed bottom-4 end-4 z-50 inline-flex items-center gap-1 p-1 rounded-lg border border-[var(--border-strong)] bg-[var(--surface-elevated)] shadow-sm"
    >
      {(['agency', 'portal', 'guest'] as const).map((shell) => (
        <button
          key={shell}
          type="button"
          role="tab"
          aria-selected={activeShell === shell}
          onClick={() => setActiveShell(shell)}
          className={`px-3 py-1.5 rounded-md text-xs font-medium transition-colors ${
            activeShell === shell
              ? 'bg-[var(--accent-solid)] text-[var(--accent-on-solid)]'
              : 'text-[var(--text-secondary)] hover:text-[var(--text-primary)]'
          }`}
        >
          {shell === 'agency' ? 'Agency Shell' : shell === 'portal' ? 'Client Portal' : 'Guest View (/g/*)'}
        </button>
      ))}
    </div>
  );

  if (activeShell === 'portal') {
    return (
      <>
        <ClientPortalShell
          agencyName="Core MKT Agency"
          portalDomain="portal.agency.localhost"
          activeBrand={activeBrand}
          availableBrands={DEMO_BRANDS}
          onSwitchBrand={setSelectedBrandId}
          isPreview={isPreview}
          previewActorLabel="Owner Preview"
          onExitPreview={() => setActiveShell('agency')}
          pageTitle="Client Deliverables & Approvals"
          pageSubtitle="Only client_visible items authorized by active module + portal policy + role permission appear here."
        >
          <div className="flex items-center justify-between gap-4 rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)] p-4">
            <div className="text-start">
              <p className="text-sm font-medium">Portal Preview Simulation</p>
              <p className="text-xs text-[var(--text-secondary)]">
                Toggle read-only preview mode to verify the exclusive --status-portal boundary bar.
              </p>
            </div>
            <button
              type="button"
              onClick={() => setIsPreview((v) => !v)}
              className="px-3 py-1.5 rounded-md border border-[var(--border-subtle)] bg-[var(--surface-subtle)] text-xs font-medium hover:border-[var(--border-strong)]"
            >
              {isPreview ? 'Simulate Real Client' : 'Enable Preview Bar'}
            </button>
          </div>

          <section className="rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)] divide-y divide-[var(--border-subtle)]">
            <div className="p-4 flex items-center justify-between gap-4">
              <div className="text-start">
                <p className="text-sm font-medium">Q1 Performance Campaign — Creative Batch #04</p>
                <p className="text-xs text-[var(--text-secondary)]">
                  Shared with {activeBrand.displayName} · Ready for review
                </p>
              </div>
              <button
                type="button"
                disabled={isPreview}
                className="px-3.5 py-2 rounded-md bg-[var(--accent-solid)] text-[var(--accent-on-solid)] text-xs font-medium disabled:opacity-50"
              >
                Approve Creative
              </button>
            </div>
            <div className="p-4 flex items-center justify-between gap-4">
              <div className="text-start">
                <p className="text-sm font-medium">Monthly Media Investment Summary</p>
                <p className="text-xs text-[var(--text-secondary)]">
                  Read-only statement · Deterministic BIGINT minor units
                </p>
              </div>
              <span className="rtl-physical-surface font-mono tabular-nums text-sm font-medium" dir="ltr">
                BRL 14,500.00
              </span>
            </div>
          </section>
        </ClientPortalShell>
        {shellSwitcher}
      </>
    );
  }

  if (activeShell === 'guest') {
    return (
      <>
        <GuestViewShell
          agencyName="Core MKT Agency"
          scopeLabel="Scoped action: view, approve"
          expiresLabel="Expires in 72h"
          pageTitle="Creative Approval #CR-2026-014"
          pageSubtitle="Post-gate external view protected by anti-unfurling confirmation and host-locked guest session."
        >
          <div className="rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)] p-6 space-y-4">
            <div className="flex items-center justify-between gap-4">
              <span className="text-sm font-medium">Asset Reference</span>
              <span className="rtl-physical-surface font-mono tabular-nums text-xs text-[var(--text-secondary)]" dir="ltr">
                CR-2026-014 · 1080×1350
              </span>
            </div>

            <div
              className="rtl-physical-surface rounded-md border border-[var(--border-subtle)] bg-[var(--surface-subtle)] p-8 text-center text-sm text-[var(--text-secondary)]"
              dir="ltr"
            >
              Physical LTR creative surface (.rtl-physical-surface)
            </div>

            <div className="flex items-center justify-end gap-2.5 pt-2">
              <button
                type="button"
                className="px-3.5 py-2 rounded-md border border-[var(--border-subtle)] bg-[var(--surface-subtle)] text-xs font-medium"
              >
                Request Revision
              </button>
              <button
                type="button"
                className="inline-flex items-center gap-1.5 px-4 py-2 rounded-md bg-[var(--accent-solid)] text-[var(--accent-on-solid)] text-xs font-medium"
              >
                <IconCheck className="h-3.5 w-3.5" />
                <span>Approve Deliverable</span>
              </button>
            </div>
          </div>
        </GuestViewShell>
        {shellSwitcher}
      </>
    );
  }

  return (
    <>
      <AgencyShell
        agencyName="Core MKT Agency"
        workspaceDomain="erp.agency.localhost"
        pageTitle="Milestone 1 — Core Foundation"
        pageSubtitle="Multi-tenant RLS, Domain Tenancy, RBAC, AEAD Vault, Guest Links, and Calma Operacional Shells."
        navItems={agencyNav}
        secondaryActions={
          <button
            type="button"
            onClick={() => {
              setIsPreview(true);
              setActiveShell('portal');
            }}
            className="inline-flex items-center gap-1.5 px-3 py-2 rounded-md border border-[var(--border-subtle)] bg-[var(--surface-subtle)] text-xs font-medium hover:border-[var(--border-strong)]"
          >
            <IconEye className="h-3.5 w-3.5" />
            <span>Preview Client Portal</span>
          </button>
        }
        primaryAction={
          <button
            type="button"
            onClick={() => setActiveShell('guest')}
            className="px-3.5 py-2 rounded-md bg-[var(--accent-solid)] text-[var(--accent-on-solid)] text-xs font-medium"
          >
            Open Guest View
          </button>
        }
      >
        <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
          <article className="rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)] p-4 space-y-1">
            <p className="text-xs text-[var(--text-secondary)]">PostgreSQL 16 Forced RLS</p>
            <p className="text-2xl font-semibold font-mono tabular-nums">15</p>
            <p className="text-xs text-[var(--text-tertiary)]">Tenant-isolated core tables</p>
          </article>

          <article className="rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)] p-4 space-y-1">
            <p className="text-xs text-[var(--text-secondary)]">Domain Tenancy Scopes</p>
            <p className="text-2xl font-semibold font-mono tabular-nums">3</p>
            <p className="text-xs text-[var(--text-tertiary)]">both · agency_only · portal_only</p>
          </article>

          <article className="rounded-lg border border-[var(--border-subtle)] bg-[var(--surface-base)] p-4 space-y-1">
            <p className="text-xs text-[var(--text-secondary)]">Secrets Vault & Guest Gate</p>
            <p className="text-2xl font-semibold font-mono tabular-nums inline-flex items-center gap-1.5">
              <IconShield className="h-5 w-5 text-[var(--text-secondary)]" />
              <span>AEAD</span>
            </p>
            <p className="text-xs text-[var(--text-tertiary)]">AES-256-GCM + Anti-unfurling /g/*</p>
          </article>
        </div>
      </AgencyShell>
      {shellSwitcher}
    </>
  );
}
