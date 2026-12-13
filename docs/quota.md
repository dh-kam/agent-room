# 쿼터

## 원천

- `agent-profile usage --format json`
- 최상위 UsageReport 배열, 단일 지정 시 객체
- 윈도우: label, remaining_percent(권위값, 0=소진), used_percent, resets_at
- 보고: tool, profile, account, plan, status, credits, updated_at

## 정규화

- 계정×풀(tool/profile/pool) 단위
- percent, remaining_percent, reset_at, observed_at 보존
- 윈도우 없는 보고는 unknown, 소진으로 변환 금지
- 15분 무갱신 시 stale 표시
- 소진은 remaining_percent == 0일 때만
