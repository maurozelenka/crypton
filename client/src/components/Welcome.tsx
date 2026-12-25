import { memo, type ReactNode } from "react";
import {
  Braces,
  Bug,
  CheckCircle2,
  Layers,
  ListChecks,
  Lock,
  Radar,
  Scale,
  ScanSearch,
  Shield,
  ShieldAlert,
  Sparkles,
} from "lucide-react";
import {
  BUILTIN_CYBER_DOMAINS,
  resolveDomainAndSpec,
  type CyberDomain,
  type StudioProfile,
} from "./cyberRoles";

export type { StudioProfile };

export const accents: Record<string, string> = {
  Ember: "#ff5b50",
  Iris: "#ac90ff",
  Ocean: "#61b8ff",
  Jade: "#4ad8ad",
  Rose: "#ff83b7",
};

const DOMAIN_ICONS: Record<StudioProfile, typeof Braces> = {
  code: Braces,
  red: ShieldAlert,
  blue: Shield,
  purple: Layers,
  cti: Radar,
  grc: Scale,
};

// Reuse one static line field. Mirroring it leaves the center clear at any width.
const Contours = memo(function Contours() {
  return (
    <svg
      className="contours"
      aria-hidden="true"
      viewBox="0 0 1200 400"
      preserveAspectRatio="none"
    >
      <defs>
        <linearGradient id="ridge">
          <stop stopColor="currentColor" stopOpacity=".16" />
          <stop offset=".26" stopColor="currentColor" stopOpacity=".8" />
          <stop offset=".75" stopColor="currentColor" stopOpacity=".24" />
          <stop offset="1" stopColor="currentColor" stopOpacity="0" />
        </linearGradient>
        <g id="field" stroke="url(#ridge)" fill="none" strokeWidth=".85">
          {Array.from({ length: 42 }, (_, i) => (
            <path
              key={i}
              d={`M-12 ${110 + i * 4} C 156 ${55 + i * 7}, 225 ${355 - i * 6}, 330 ${192 + i * 1.6} S 468 ${130 + i * 1.6}, 570 204`}
            />
          ))}
        </g>
      </defs>
      <g className="contours-wave-a">
        <use href="#field" />
      </g>
      <g className="contours-wave-b">
        <use href="#field" transform="translate(1200 400) rotate(180)" />
      </g>
    </svg>
  );
});

export function Welcome({
  cyber,
  showCyberSuite = false,
  domains = BUILTIN_CYBER_DOMAINS,
  profile = "code",
  specialization = "",
  onChangeProfile,
  onChangeSpecialization,
  prompt,
  onPrompt,
}: {
  cyber?: boolean;
  showCyberSuite?: boolean;
  domains?: CyberDomain[];
  profile?: StudioProfile;
  specialization?: string;
  onChangeProfile?: (next: StudioProfile) => void;
  onChangeSpecialization?: (specId: string) => void;
  prompt: ReactNode;
  onPrompt: (value: string) => void;
}) {
  const { domain, spec } = resolveDomainAndSpec(domains, profile, specialization);
  const headline = cyber ? "What are we reviewing" : domain.headline;
  const DomainIcon = DOMAIN_ICONS[domain.id] ?? Sparkles;

  const cyberIdeas = [
    [ScanSearch, "Scope", "Help me define audit scope and exclusions for "],
    [Bug, "Triage", "Prioritize these redacted findings by impact and confidence: "],
    [ListChecks, "Remediation", "Suggest a remediation and regression checklist for "],
  ] as const;

  return (
    <div className="welcome">
      <div className="studio-emblem">
        <Contours />
        <img src="/logo.png" alt="Crypton" />
      </div>

      {showCyberSuite && !cyber && onChangeProfile && (
        <div className="role-workbench">
          <div className="profile-switcher" role="tablist" aria-label="Cybersecurity domain">
            {domains.map((d) => {
              const Icon = DOMAIN_ICONS[d.id] ?? Sparkles;
              return (
                <button
                  key={d.id}
                  type="button"
                  role="tab"
                  aria-selected={profile === d.id}
                  data-active={profile === d.id ? "true" : undefined}
                  data-profile={d.id}
                  title={d.subtitle}
                  onClick={() => onChangeProfile(d.id)}
                >
                  <Icon size={13} />
                  {d.label}
                </button>
              );
            })}
          </div>

          {domain.specializations.length > 1 && onChangeSpecialization && (
            <div className="spec-strip" role="tablist" aria-label="Role specialization">
              {domain.specializations.map((sp) => (
                <button
                  key={sp.id}
                  type="button"
                  role="tab"
                  aria-selected={spec.id === sp.id}
                  data-active={spec.id === sp.id ? "true" : undefined}
                  title={sp.shortDesc}
                  onClick={() => onChangeSpecialization(sp.id)}
                >
                  {sp.label}
                </button>
              ))}
            </div>
          )}

          {spec.frameworkRef && (
            <div className="spec-meta">
              <span className="spec-meta-ref">{spec.frameworkRef}</span>
              {spec.readOnly && (
                <span className="spec-badge" title="File mutations and shell commands are disabled by role policy">
                  <Lock size={10} />
                  Read-only
                </span>
              )}
              {!spec.readOnly && spec.autoVerify && (
                <span className="spec-badge" title="Runs automated verification checks after patches">
                  <CheckCircle2 size={10} />
                  Auto-verify
                </span>
              )}
            </div>
          )}
        </div>
      )}

      <h1>
        {headline}
        <span>?</span>
      </h1>
      {prompt}
      <div className="suggestions">
        {cyber
          ? cyberIdeas.map(([Icon, title, text]) => (
              <button key={title} onClick={() => onPrompt(text)}>
                <Icon size={15} />
                {title}
              </button>
            ))
          : spec.shortcuts.map((sc) => (
              <button key={sc.label} onClick={() => onPrompt(sc.prompt)}>
                <DomainIcon size={14} />
                {sc.label}
              </button>
            ))}
      </div>
    </div>
  );
}
