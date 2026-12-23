import MysqlInstanceOverview from './mysqlInstanceOverview';
import MysqlInstanceSummary from './mysqlInstanceSummary';
import MySQLInstancesCompare from './mysqlInstancesCompare';
import PXCGaleraClusterSummary from './pxcGaleraClusterSummary';
import PXCGaleraNodesCompare from './pxcGaleraNodesCompare';
import PXCGaleraNodeSummary from './pxcGaleraNodeSummary';
import ProxysqlInstanceSummary from './proxysqlInstanceSummary';
import MySQLUserDetails from './mysqlUserDetails';
import MysqlGroupReplicationSummary from './mysqlGroupReplicationSummary';
import MysqlMyRocksDetails from './mysqlMyRocksDetails';
import MysqlPerformanceSchemaDetails from './mysqlPerformanceSchemaDetails';
import MysqlReplicationSummary from './mysqlReplicationSummary';
import HaproxyInstanceSummary from './haproxyInstanceSummary';
import MysqlWaitEventAnalysesDetails from './mysqlWaitEventAnalysesDetails';
import MysqlCommandHandlerCountersCompare from './mysqlCommandHandlerCountersCompare';
import MysqlInnoDBCompressionDetails from './mysqlInnodbCompressionDetails';
import MysqlAmazonAuroraDetails from './mysqlAmazonAuroraDetails';
import MysqlInnodbDetails from '@pages/dashboards/mysql/mysqlInnodbDetails';
import MysqlMyisamAriaDetails from '@pages/dashboards/mysql/mysqlMyisamAriaDetails';
import MysqlQueryResponseTimeDetails from '@pages/dashboards/mysql/mysqlQueryResponseTimeDetails';
import MysqlTableDetails from '@pages/dashboards/mysql/mysqlTableDetails';
import DashboardInterface from '@interfaces/dashboard';

export const MysqlDashboards = {
  haproxyInstanceSummary: new HaproxyInstanceSummary(),
  mysqlAmazonAuroraDetails: new MysqlAmazonAuroraDetails(),
  mysqlCommandHandlerCountersCompare: new MysqlCommandHandlerCountersCompare(),
  mysqlGroupReplicationSummary: new MysqlGroupReplicationSummary(),
  mysqlInnodbCompressionDetails: new MysqlInnoDBCompressionDetails(),
  mysqlInnodbDetails: new MysqlInnodbDetails(),
  mysqlInstanceOverview: new MysqlInstanceOverview(),
  mysqlInstancesCompare: new MySQLInstancesCompare(),
  mysqlInstanceSummary: new MysqlInstanceSummary(),
  mysqlMyisamAriaDetails: new MysqlMyisamAriaDetails(),
  mysqlMyRocksDetails: new MysqlMyRocksDetails(),
  mysqlPerformanceSchemaDetails: new MysqlPerformanceSchemaDetails(),
  mysqlQueryResponseTimeDetails: new MysqlQueryResponseTimeDetails(),
  mysqlReplicationSummary: new MysqlReplicationSummary(),
  mysqlTableDetails: new MysqlTableDetails(),
  mysqlUserDetails: new MySQLUserDetails(),
  mysqlWaitEventAnalysesDetails: new MysqlWaitEventAnalysesDetails(),
  proxysqlInstanceSummary: new ProxysqlInstanceSummary(),
  pxcGaleraClusterSummary: new PXCGaleraClusterSummary(),
  pxcGaleraNodesCompare: new PXCGaleraNodesCompare(),
  pxcGaleraNodeSummary: new PXCGaleraNodeSummary(),
};

export type MysqlDashboardsType = typeof MysqlDashboards & Record<string, DashboardInterface>;

export default MysqlDashboards;
