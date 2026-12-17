/**
 * Sample service used by the localforce oracle. It classifies accounts by
 * annual revenue and is called from AccountTierTrigger before insert/update.
 */
public with sharing class AccountTierService {
    public static final Decimal ENTERPRISE_THRESHOLD = 10000000;
    public static final Decimal MID_MARKET_THRESHOLD = 1000000;

    public static String tierFor(Decimal annualRevenue) {
        if (annualRevenue == null) {
            return 'Unknown';
        }
        if (annualRevenue < 0) {
            throw new IllegalArgumentException('Annual revenue cannot be negative: ' + annualRevenue);
        }
        if (annualRevenue >= ENTERPRISE_THRESHOLD) {
            return 'Enterprise';
        }
        if (annualRevenue >= MID_MARKET_THRESHOLD) {
            return 'Mid-Market';
        }
        return 'SMB';
    }

    public static void applyTiers(List<Account> accounts) {
        for (Account acct : accounts) {
            acct.Description = 'Tier: ' + tierFor(acct.AnnualRevenue);
        }
    }
}
