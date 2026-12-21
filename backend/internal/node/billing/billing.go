package billing

import (
	"errors"
	"math/big"
	"sort"
)

const (
	MinorScale       = 10000 // 1 minor (0.01 ₮) = 10000 micros (1e-6 ₮)
	ProfileScale     = 1_000_000
	ChargeStepMinor  = 1000 // 10 ₮ in 0.01 ₮ minor units
	ChargeStepMicros = ChargeStepMinor * MinorScale
)

type Contour string

const (
	ContourShared    Contour = "shared"
	ContourExclusive Contour = "exclusive"
)

type ExpenseStatus string

const (
	ExpenseActive    ExpenseStatus = "active"
	ExpensePlanned   ExpenseStatus = "planned"
	ExpenseCompleted ExpenseStatus = "completed"
)

type Expense struct {
	ExpenseID           string        `json:"expense_id,omitempty"`
	NodeID              string        `json:"node_id,omitempty"`
	Purpose             string        `json:"purpose"`
	Contour             Contour       `json:"contour"`
	OriginalAmountMinor int64         `json:"original_amount_minor"`
	OriginalCurrency    string        `json:"original_currency"`
	FXRateMicros        int64         `json:"fx_rate_micros"`
	AmountTrafficMinor  int64         `json:"amount_traffic_minor,omitempty"`
	PeriodStart         string        `json:"period_start"`
	PeriodEnd           string        `json:"period_end"`
	PlannedChange       string        `json:"planned_change,omitempty"`
	Status              ExpenseStatus `json:"status"`
	Version             int64         `json:"version,omitempty"`
}

type Params struct {
	ReserveRateBP         int64
	ModelVersion          string
	ForecastWeights       [3]int64 // oldest, middle, latest; percentages
	FXRubPerTrafficMicros int64
	DebtNoticeDays        int64
}

func DefaultParams() Params {
	return Params{
		ReserveRateBP:         5000,
		ModelVersion:          "billing-model-v1",
		ForecastWeights:       [3]int64{10, 30, 60},
		FXRubPerTrafficMicros: 1_000_000,
		DebtNoticeDays:        30,
	}
}

func (p Params) Validate() error {
	if p.ReserveRateBP < 0 || p.FXRubPerTrafficMicros <= 0 || p.DebtNoticeDays <= 0 || p.ModelVersion == "" {
		return ErrInvalid
	}
	var sum int64
	for _, w := range p.ForecastWeights {
		if w < 0 {
			return ErrInvalid
		}
		sum += w
	}
	if sum != 100 {
		return ErrInvalid
	}
	return nil
}

// Payer is a payer of the shared contour. ProfilesMicros is the average active
// profile count in micro-profiles (ProfileScale = 1,000,000).
type Payer struct {
	AccountID      string
	ProfilesMicros int64
	TrafficBytes   int64
}

type Components struct {
	ProfilesMicros int64 `json:"profiles_micros"`
	ServersMicros  int64 `json:"servers_micros"`
	TrafficMicros  int64 `json:"traffic_micros"`
}

type Charge struct {
	AccountID            string
	ProfilesMicros       int64
	TrafficBytes         int64
	Components           Components
	ExactMicros          int64
	OrdinaryRoundedMinor int64
	AdjustmentMinor      int64
	FinalMinor           int64
}

type PeriodResult struct {
	PeriodID           string
	Params             Params
	SharedCostMinor    int64
	BudgetExactMicros  int64
	BudgetMinor        int64
	FundRoundingMicros int64
	N                  int64
	PProfilesMicros    int64
	TTrafficBytes      int64
	Charges            []Charge
	TotalChargesMinor  int64
}

// ConvertMinor converts an original-currency minor amount to Traffic minor
// units using a fixed period rate (micros, 1e6 = 1.0), rounding half up.
func ConvertMinor(originalMinor, rateMicros int64) (int64, error) {
	if originalMinor < 0 || rateMicros <= 0 {
		return 0, ErrInvalid
	}
	num := new(big.Int).Mul(big.NewInt(originalMinor), big.NewInt(rateMicros))
	num.Add(num, big.NewInt(500_000))
	num.Quo(num, big.NewInt(1_000_000))
	if !num.IsInt64() {
		return 0, ErrInvalid
	}
	return num.Int64(), nil
}

func sharedCost(expenses []Expense) (int64, error) {
	var total int64
	for _, e := range expenses {
		if e.AmountTrafficMinor < 0 || e.FXRateMicros <= 0 || e.OriginalAmountMinor < 0 {
			return 0, ErrInvalid
		}
		switch e.Contour {
		case ContourShared, ContourExclusive:
		default:
			return 0, ErrInvalid
		}
		if e.Contour != ContourShared || e.Status != ExpenseActive {
			continue
		}
		if total > int64(^uint64(0)>>1)-e.AmountTrafficMinor {
			return 0, ErrInvalid
		}
		total += e.AmountTrafficMinor
	}
	return total, nil
}

// Calculate computes the period budget and charges per billing-model.md.
// Only active shared expenses contribute to C_sh; exclusive servers are free.
func Calculate(periodID string, params Params, expenses []Expense, payers []Payer) (PeriodResult, error) {
	if periodID == "" || params.Validate() != nil {
		return PeriodResult{}, ErrInvalid
	}
	costMinor, err := sharedCost(expenses)
	if err != nil {
		return PeriodResult{}, err
	}
	seen := make(map[string]bool, len(payers))
	var pTotal, tTotal int64
	for _, p := range payers {
		if p.AccountID == "" || seen[p.AccountID] || p.ProfilesMicros < 0 || p.TrafficBytes < 0 {
			return PeriodResult{}, ErrInvalid
		}
		seen[p.AccountID] = true
		if pTotal > int64(^uint64(0)>>1)-p.ProfilesMicros || tTotal > int64(^uint64(0)>>1)-p.TrafficBytes {
			return PeriodResult{}, ErrInvalid
		}
		pTotal += p.ProfilesMicros
		tTotal += p.TrafficBytes
	}
	result := PeriodResult{
		PeriodID: periodID, Params: params, SharedCostMinor: costMinor,
		N: int64(len(payers)), PProfilesMicros: pTotal, TTrafficBytes: tTotal,
	}
	// Budget in minor units: B_sh = (1 + r) * C_sh, then rounded to 10 ₮ half-up.
	budgetExactMinor := new(big.Rat).Mul(big.NewRat(costMinor, 1), big.NewRat(10000+params.ReserveRateBP, 10000))
	budgetExactMicrosRat := new(big.Rat).Mul(budgetExactMinor, big.NewRat(MinorScale, 1))
	budgetMicros := roundRatToStep(budgetExactMicrosRat, ChargeStepMicros)
	if budgetMicros < 0 || budgetMicros%MinorScale != 0 {
		return PeriodResult{}, ErrInvalid
	}
	result.BudgetMinor = budgetMicros / MinorScale
	result.BudgetExactMicros = roundRatHalfUp(budgetExactMicrosRat)
	result.FundRoundingMicros = result.BudgetMinor*MinorScale - result.BudgetExactMicros
	if len(payers) == 0 || costMinor == 0 {
		return result, nil
	}

	one := big.NewRat(1, 1)

	nRat := big.NewRat(result.N, 1)
	weightsProfiles := big.NewRat(375, 1000)
	weightsServers := big.NewRat(375, 1000)
	weightsTraffic := big.NewRat(250, 1000)
	charges := make([]Charge, 0, len(payers))
	exacts := make([]*big.Rat, 0, len(payers))
	for _, p := range payers {
		var pFraction, tFraction *big.Rat
		if pTotal == 0 {
			pFraction = new(big.Rat).Quo(one, nRat)
		} else {
			pFraction = new(big.Rat).Quo(big.NewRat(p.ProfilesMicros, 1), big.NewRat(pTotal, 1))
		}
		if tTotal == 0 {
			tFraction = new(big.Rat).Quo(one, nRat)
		} else {
			tFraction = new(big.Rat).Quo(big.NewRat(p.TrafficBytes, 1), big.NewRat(tTotal, 1))
		}
		serverShare := new(big.Rat).Quo(one, nRat)
		profilesShare := new(big.Rat).Mul(weightsProfiles, pFraction)
		serversShare := new(big.Rat).Mul(weightsServers, serverShare)
		trafficShare := new(big.Rat).Mul(weightsTraffic, tFraction)

		budgetRat := big.NewRat(budgetMicros, 1)
		profilesMicrosRat := new(big.Rat).Mul(budgetRat, profilesShare)
		serversMicrosRat := new(big.Rat).Mul(budgetRat, serversShare)
		trafficMicrosRat := new(big.Rat).Mul(budgetRat, trafficShare)
		exactRat := new(big.Rat).Add(new(big.Rat).Add(profilesMicrosRat, serversMicrosRat), trafficMicrosRat)
		ordinaryMicros := roundRatToStep(exactRat, ChargeStepMicros)
		charges = append(charges, Charge{
			AccountID:            p.AccountID,
			ProfilesMicros:       p.ProfilesMicros,
			TrafficBytes:         p.TrafficBytes,
			Components:           Components{ProfilesMicros: roundRatHalfUp(profilesMicrosRat), ServersMicros: roundRatHalfUp(serversMicrosRat), TrafficMicros: roundRatHalfUp(trafficMicrosRat)},
			ExactMicros:          roundRatHalfUp(exactRat),
			OrdinaryRoundedMinor: ordinaryMicros / MinorScale,
			FinalMinor:           ordinaryMicros / MinorScale,
		})
		exacts = append(exacts, exactRat)
	}

	// Deterministic account order for stable tie-breaking.
	order := make([]int, len(charges))
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(i, j int) bool { return charges[order[i]].AccountID < charges[order[j]].AccountID })
	sumRounded := int64(0)
	for i := range charges {
		sumRounded += charges[i].FinalMinor
	}
	diffMinor := result.BudgetMinor - sumRounded
	if diffMinor%ChargeStepMinor != 0 {
		return PeriodResult{}, ErrBudgetMismatch
	}
	steps := diffMinor / ChargeStepMinor
	for steps != 0 {
		best := -1
		var bestDiff *big.Rat
		for _, idx := range order {
			roundedMicros := new(big.Rat).Mul(big.NewRat(charges[idx].FinalMinor, 1), big.NewRat(MinorScale, 1))
			var candidate *big.Rat
			if steps > 0 {
				// Largest underpayment after rounding down: exact - rounded.
				candidate = new(big.Rat).Sub(exacts[idx], roundedMicros)
			} else {
				// Largest overpayment after rounding up: rounded - exact.
				candidate = new(big.Rat).Sub(roundedMicros, exacts[idx])
				if charges[idx].FinalMinor < ChargeStepMinor {
					continue
				}
			}
			if best == -1 {
				best, bestDiff = idx, candidate
				continue
			}
			cmp := candidate.Cmp(bestDiff)
			if cmp == 0 {
				cmp = exacts[idx].Cmp(exacts[best])
			}
			if cmp > 0 {
				best, bestDiff = idx, candidate
			}
		}
		if best == -1 {
			return PeriodResult{}, ErrBudgetMismatch
		}
		if steps > 0 {
			charges[best].FinalMinor += ChargeStepMinor
			steps--
		} else {
			charges[best].FinalMinor -= ChargeStepMinor
			steps++
		}
	}
	// Restore input payer order in the result, keeping stable account ordering only for allocation.
	byAccount := make(map[string]Charge, len(charges))
	for _, c := range charges {
		byAccount[c.AccountID] = c
	}
	ordered := make([]Charge, 0, len(payers))
	for _, p := range payers {
		c := byAccount[p.AccountID]
		c.AdjustmentMinor = c.FinalMinor - c.OrdinaryRoundedMinor
		ordered = append(ordered, c)
		result.TotalChargesMinor += c.FinalMinor
	}
	result.Charges = ordered
	if result.TotalChargesMinor != result.BudgetMinor {
		return PeriodResult{}, ErrBudgetMismatch
	}
	return result, nil
}

// Forecast applies recency weights (oldest, middle, latest) to the last three
// closed charges and rounds half up to minor units.
func Forecast(charges [3]int64, weights [3]int64) (int64, error) {
	if charges[0] < 0 || charges[1] < 0 || charges[2] < 0 {
		return 0, ErrInvalid
	}
	var sum int64
	for i := range charges {
		if weights[i] < 0 {
			return 0, ErrInvalid
		}
		sum += weights[i]
	}
	if sum != 100 {
		return 0, ErrInvalid
	}
	num := new(big.Int)
	for i := range charges {
		num.Add(num, new(big.Int).Mul(big.NewInt(charges[i]), big.NewInt(weights[i])))
	}
	num.Add(num, big.NewInt(50))
	num.Quo(num, big.NewInt(100))
	if !num.IsInt64() {
		return 0, ErrInvalid
	}
	return num.Int64(), nil
}

// Median returns the median of non-negative charges; for an even count the two
// middle values are averaged and rounded half up.
func Median(values []int64) (int64, error) {
	if len(values) == 0 {
		return 0, ErrInvalid
	}
	sorted := append([]int64(nil), values...)
	for _, v := range sorted {
		if v < 0 {
			return 0, ErrInvalid
		}
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	mid := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[mid], nil
	}
	num := new(big.Int).Add(big.NewInt(sorted[mid-1]), big.NewInt(sorted[mid]))
	num.Add(num, big.NewInt(1))
	num.Quo(num, big.NewInt(2))
	if !num.IsInt64() {
		return 0, errors.New("median overflow")
	}
	return num.Int64(), nil
}

func floorDiv(a, b *big.Int) *big.Int {
	q, _ := new(big.Int).QuoRem(a, b, new(big.Int))
	return q
}

// roundRatToStep rounds non-negative r to the nearest multiple of step (half up).
func roundRatToStep(r *big.Rat, step int64) int64 {
	if r.Sign() < 0 || step <= 0 {
		return 0
	}
	// q = floor((r + step/2) / step) * step, exact rational arithmetic.
	half := big.NewRat(step, 2)
	x := new(big.Rat).Add(r, half)
	x.Quo(x, big.NewRat(step, 1))
	q := floorDiv(new(big.Int).Set(x.Num()), new(big.Int).Set(x.Denom()))
	q.Mul(q, big.NewInt(step))
	return q.Int64()
}

// roundRatHalfUp rounds non-negative r to the nearest integer (half up).
func roundRatHalfUp(r *big.Rat) int64 {
	if r.Sign() < 0 {
		return 0
	}
	x := new(big.Rat).Add(r, big.NewRat(1, 2))
	return floorDiv(new(big.Int).Set(x.Num()), new(big.Int).Set(x.Denom())).Int64()
}
