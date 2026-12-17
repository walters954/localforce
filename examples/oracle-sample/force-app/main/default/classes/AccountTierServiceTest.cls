@IsTest
private class AccountTierServiceTest {
    @IsTest
    static void classifiesRevenueBands() {
        Assert.areEqual('Unknown', AccountTierService.tierFor(null));
        Assert.areEqual('SMB', AccountTierService.tierFor(999999.99));
        Assert.areEqual('Mid-Market', AccountTierService.tierFor(1000000));
        Assert.areEqual('Enterprise', AccountTierService.tierFor(10000000));
    }

    @IsTest
    static void rejectsNegativeRevenue() {
        try {
            AccountTierService.tierFor(-5);
            Assert.fail('Expected IllegalArgumentException');
        } catch (IllegalArgumentException e) {
            Assert.areEqual('Annual revenue cannot be negative: -5', e.getMessage());
        }
    }

    @IsTest
    static void triggerStampsTierOnBulkInsertAndUpdate() {
        List<Account> accounts = new List<Account>();
        for (Integer i = 0; i < 200; i++) {
            accounts.add(new Account(Name = 'Oracle ' + i, AnnualRevenue = i * 100000));
        }
        Test.startTest();
        insert accounts;
        Test.stopTest();

        Map<String, Integer> countsByDescription = new Map<String, Integer>();
        for (Account acct : [SELECT Description FROM Account WHERE Name LIKE 'Oracle %']) {
            Integer current = countsByDescription.get(acct.Description);
            countsByDescription.put(acct.Description, current == null ? 1 : current + 1);
        }
        Assert.areEqual(10, countsByDescription.get('Tier: SMB'));
        Assert.areEqual(90, countsByDescription.get('Tier: Mid-Market'));
        Assert.areEqual(100, countsByDescription.get('Tier: Enterprise'));

        Account first = [SELECT Id FROM Account WHERE Name = 'Oracle 0'];
        first.AnnualRevenue = 50000000;
        update first;
        Assert.areEqual('Tier: Enterprise', [SELECT Description FROM Account WHERE Id = :first.Id].Description);
    }

    @IsTest
    static void knownFailureIsReportedTheSameWay() {
        // Intentionally failing assertion: the oracle must agree on failures
        // and on the exact message, not only on passes.
        Assert.areEqual('Enterprise', AccountTierService.tierFor(5), 'small revenue is not enterprise');
    }
}
