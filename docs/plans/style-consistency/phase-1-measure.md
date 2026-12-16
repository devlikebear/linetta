# 1. 자동 검사의 범위와 대화 호흡 표시

## 먼저 실패할 테스트

- [ ] engine/internal/style에서 전체 글자 수와 대사 비중이 같아도 긴 발화 2개와 짧은 발화 8개를 구분한다. 연속 6개는 한 구간이며 장면 경계를 넘지 않는다.
- [ ] 무대사, 홀수·짝수 중앙값, 직선·곡선 큰따옴표, 내적 독백, 지문 속 인용, 빈 문단, 한글과 문장부호를 검증한다.
- [ ] engine/internal/engineapp/mcp_style_test.go에서 total이 0이면서 대사 편차가 있는 응답과 기존 소비자의 호환성을 검증한다.

## 작업

- [ ] engine/internal/style/scenes.go의 Paragraphs와 stats.go의 Measure를 재사용한다. 문단 앞뒤 공백을 정리하고 큰따옴표로 시작하는 문단만 센다. 바깥 따옴표를 제외하고 내부 공백과 문장부호를 포함한 rune 길이를 쓴다. 인물별 발화 수로 해석하지 않는다.
- [ ] 문단 수, 중앙값, 본문 1천 자당 대사 문단 수, 4개 이상 연속 구간의 수와 시작·끝 문단을 산출한다. 본문 길이는 문단 구분자를 제외하고 내부 공백을 포함한다. 표본이 없으면 중앙값은 null이다. 긴 목록은 잘림 여부를 표시한다.
- [ ] engine/internal/mcphost/tools_style.go에서 기존 total과 violations를 유지하고 측정값과 검사 범위를 별도로 반환한다. 내장 패턴, 사용자 규칙 활성 여부, 의미 검수 여부를 구분한다. budget.go의 축약 응답도 확인한다.
- [ ] engine/internal/agent/prompt.go에서 자동 탐지 결과만으로 문체 합격을 선언하지 않도록 한다. 검수 상태 표시는 모델의 자유 서술에만 의존하지 않고 도구 결과에서 생성한다.

## 완료 확인

engine에서 `go test ./internal/style ./internal/mcphost ./internal/engineapp ./internal/agent` 실행. 9화 v6가 있으면 128개, 16.5자, 9구간을 재현한다. 보고 예시는 “자동 패턴 0건 · 대사 4개 이상 연속 9곳 · 문맥 미검수”다. 짧은 대사를 자동으로 고치거나 저장을 차단하지 않는다.
