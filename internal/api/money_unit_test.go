package api

import (
	"errors"
	"testing"

	commonv1 "github.com/ugurkorkmaz/tranche/internal/contracts/common/v1"
)

func TestRequireMoneyInUnit(t *testing.T) {
	cases := []struct {
		name    string
		money   *commonv1.Money
		want    int64
		wantErr bool
	}{
		{name: "matching", money: &commonv1.Money{Currency: "TRY", Scale: 2, Amount: 1234}, want: 1234},
		{name: "nil", money: nil, wantErr: true},
		{name: "missing currency", money: &commonv1.Money{Scale: 2, Amount: 1234}, wantErr: true},
		{name: "wrong currency", money: &commonv1.Money{Currency: "USD", Scale: 2, Amount: 1234}, wantErr: true},
		{name: "currency lowercase not normalized", money: &commonv1.Money{Currency: "try", Scale: 2, Amount: 1234}, wantErr: true},
		{name: "currency whitespace not trimmed", money: &commonv1.Money{Currency: " TRY ", Scale: 2, Amount: 1234}, wantErr: true},
		{name: "wrong scale", money: &commonv1.Money{Currency: "TRY", Scale: 0, Amount: 1234}, wantErr: true},
		{name: "scale out of range", money: &commonv1.Money{Currency: "TRY", Scale: 10, Amount: 1234}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := requireMoneyInUnit("amount", tc.money, "TRY", 2)
			if tc.wantErr {
				if !errors.Is(err, ErrInvalidInput) {
					t.Fatalf("error = %v, want ErrInvalidInput", err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got=%d err=%v, want %d nil", got, err, tc.want)
			}
		})
	}
}

func TestRequireCampaignMoney(t *testing.T) {
	cases := []struct {
		name    string
		money   *commonv1.Money
		want    int64
		wantErr bool
	}{
		{name: "trimmed and uppercased currency accepted", money: &commonv1.Money{Currency: " try ", Scale: 2, Amount: 1234}, want: 1234},
		{name: "lowercase currency accepted", money: &commonv1.Money{Currency: "try", Scale: 2, Amount: 1234}, want: 1234},
		{name: "nil", money: nil, wantErr: true},
		{name: "missing currency", money: &commonv1.Money{Scale: 2, Amount: 1234}, wantErr: true},
		{name: "wrong currency", money: &commonv1.Money{Currency: "USD", Scale: 2, Amount: 1234}, wantErr: true},
		{name: "wrong scale", money: &commonv1.Money{Currency: "TRY", Scale: 1, Amount: 1234}, wantErr: true},
		{name: "scale out of range", money: &commonv1.Money{Currency: "TRY", Scale: 10, Amount: 1234}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := requireCampaignMoney("amount", tc.money, "TRY", 2)
			if tc.wantErr {
				if !errors.Is(err, ErrInvalidInput) {
					t.Fatalf("error = %v, want ErrInvalidInput", err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("got=%d err=%v, want %d nil", got, err, tc.want)
			}
		})
	}
}

func TestOptionalMoneyInUnit(t *testing.T) {
	if got, err := optionalMoneyInUnit("amount", nil, "TRY", 2); err != nil || got != 0 {
		t.Fatalf("nil optional got=%d err=%v, want 0 nil", got, err)
	}
	if _, err := optionalMoneyInUnit("amount", &commonv1.Money{Currency: "USD", Scale: 2, Amount: 1}, "TRY", 2); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("mismatch optional error = %v, want ErrInvalidInput", err)
	}
}
